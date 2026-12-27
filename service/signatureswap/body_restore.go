package signatureswap

import (
	"fmt"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// RestoreRequestBody rewrites client-supplied swapped signatures inside a raw
// Claude Messages request body. Pass-through channels forward the stored bytes
// verbatim, so the JSON-object-level RestoreRequest never reaches the wire;
// this path-level helper edits only the thinking block signature fields and
// leaves every other byte of the caller's body untouched.
func RestoreRequestBody(c *gin.Context, settings *dto.SignatureSwapSettings, body []byte) ([]byte, bool) {
	if settings == nil || len(body) == 0 {
		return body, false
	}
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		return body, false
	}
	updated := body
	changed := false
	messageIndex := 0
	messages.ForEach(func(_, message gjson.Result) bool {
		content := message.Get("content")
		blockIndex := 0
		if content.IsArray() {
			content.ForEach(func(_, block gjson.Result) bool {
				if block.Get("type").String() == "thinking" {
					signature := block.Get("signature").String()
					if signature != "" {
						if original := lookupOriginalSignature(signature); original != "" && original != signature {
							path := fmt.Sprintf("messages.%d.content.%d.signature", messageIndex, blockIndex)
							if patched, err := sjson.SetBytes(updated, path, original); err == nil {
								updated = patched
								changed = true
							}
						}
					}
				}
				blockIndex++
				return true
			})
		}
		messageIndex++
		return true
	})
	if !changed {
		return body, false
	}
	return updated, true
}
