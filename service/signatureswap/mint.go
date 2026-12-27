package signatureswap

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
)

const (
	mintMaxResponseBytes = 4 << 20
	// defaultMintThinking is the thinking object used when a source does not
	// override it. Adaptive thinking is what the sampled upstream request used.
	defaultMintThinking = `{"type":"adaptive","display":"summarized"}`
)

var errNoSignatureInMintResponse = errors.New("signature_swap: mint response did not contain a thinking signature")

// mintFromSource performs one direct Claude Messages call against a source
// channel to obtain one genuine thinking signature. It never goes through the
// relay handlers (no recursion, no billing).
func mintFromSource(plan *Plan, source dto.SignatureSwapSource) (string, error) {
	channel, err := model.CacheGetChannel(source.ChannelID)
	if err != nil {
		return "", fmt.Errorf("signature_swap: source channel %d unavailable: %w", source.ChannelID, err)
	}
	if channel.Status != common.ChannelStatusEnabled {
		return "", fmt.Errorf("signature_swap: source channel %d is disabled", source.ChannelID)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(channel.GetBaseURL()), "/")
	if baseURL == "" {
		return "", fmt.Errorf("signature_swap: source channel %d has no base url", source.ChannelID)
	}
	keys := channel.GetKeys()
	if len(keys) == 0 {
		return "", fmt.Errorf("signature_swap: source channel %d has no keys", source.ChannelID)
	}
	key := strings.Trim(strings.TrimSpace(keys[common.GetRandomInt(len(keys))]), `"`)
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("signature_swap: source channel %d has an empty key", source.ChannelID)
	}

	modelName := strings.TrimSpace(source.Model)
	if modelName == "" {
		modelName = plan.Model
	}
	maxTokens := plan.Tier.maxTokens
	if source.MaxTokens > 0 {
		maxTokens = source.MaxTokens
	}
	thinking := source.Thinking
	if len(thinking) == 0 {
		thinking = []byte(defaultMintThinking)
	}
	prompt := plan.Tier.prompt
	if prompt == "" {
		prompt = pickBuiltinPrompt(plan.Tier.maxInputTokens)
	}

	payload := map[string]any{
		"model":      modelName,
		"max_tokens": maxTokens,
		"thinking":   thinking,
		"messages": []map[string]any{
			{"role": "user", "content": prompt},
		},
		"stream": true,
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return "", err
	}

	timeoutSeconds := settingMintTimeoutSeconds(plan.Settings)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("User-Agent", "claude-cli/2.1.321 (external, cli)")

	channelSetting := channel.GetSetting()
	client, err := service.GetHttpClientWithProxySettings(channelSetting.Proxy, channelSetting)
	if err != nil {
		return "", fmt.Errorf("signature_swap: source channel %d http client: %w", source.ChannelID, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("signature_swap: source channel %d request failed: %w", source.ChannelID, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, mintMaxResponseBytes))
		preview := strings.TrimSpace(string(respBody))
		if len(preview) > 300 {
			preview = preview[:300]
		}
		return "", fmt.Errorf("signature_swap: source channel %d returned HTTP %d: %s", source.ChannelID, resp.StatusCode, preview)
	}

	// Some sources (43.131.251.155 among them) only return thinking blocks —
	// and therefore a signature — when the request is streamed.
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		signature, err := readMintStreamSignature(resp.Body)
		if err != nil {
			return "", fmt.Errorf("signature_swap: source channel %d: %w", source.ChannelID, err)
		}
		return signature, nil
	}

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, mintMaxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("signature_swap: source channel %d read response: %w", source.ChannelID, err)
	}
	var parsed dto.ClaudeResponse
	if err := common.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("signature_swap: source channel %d returned invalid JSON: %w", source.ChannelID, err)
	}
	for _, block := range parsed.Content {
		if block.Type == "thinking" && block.Signature != "" {
			return block.Signature, nil
		}
	}
	return "", errNoSignatureInMintResponse
}

// readMintStreamSignature reads a Claude SSE stream and returns the last
// thinking signature_delta it carries. Signature lines are much larger than
// bufio.Scanner's default token limit, so the buffer is raised to the same cap
// used for non-streaming responses.
func readMintStreamSignature(body io.Reader) (string, error) {
	scanner := bufio.NewScanner(io.LimitReader(body, mintMaxResponseBytes))
	scanner.Buffer(make([]byte, 64*1024), mintMaxResponseBytes)
	signature := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var event dto.ClaudeResponse
		if err := common.Unmarshal([]byte(data), &event); err != nil {
			continue
		}
		if event.Type == "error" {
			return "", fmt.Errorf("mint stream error: %v", event.Error)
		}
		if event.Type == "content_block_delta" && event.Delta != nil && event.Delta.Type == "signature_delta" && event.Delta.Signature != "" {
			signature = event.Delta.Signature
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read mint stream: %w", err)
	}
	if signature == "" {
		return "", errNoSignatureInMintResponse
	}
	return signature, nil
}

// sourceStateKey identifies a signature source for the failure counters.
func sourceStateKey(source dto.SignatureSwapSource, requestedModel string) string {
	modelName := strings.TrimSpace(source.Model)
	if modelName == "" {
		modelName = requestedModel
	}
	return fmt.Sprintf("%d|%s", source.ChannelID, modelName)
}
