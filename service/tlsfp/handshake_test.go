package tlsfp

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"
)

// TestLiveHandshake dials a real TLS endpoint through each profile. It is the
// only check that proves the ClientHello is acceptable to a real server; the
// spec-building test above only proves the structs are well formed.
func TestLiveHandshake(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	for _, name := range []string{"", "chrome", "node", "claude"} {
		t.Run(name, func(t *testing.T) {
			dialer, err := GetDialer("", name, false)
			if err != nil {
				t.Fatalf("GetDialer: %v", err)
			}
			transport := &http.Transport{}
			InstallOnTransport(transport, dialer)
			client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
			resp, err := client.Get("https://www.cloudflare.com/cdn-cgi/trace")
			if err != nil {
				t.Fatalf("GET with profile %q: %v", name, err)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			t.Logf("profile=%q proto=%s status=%d bytes=%d", name, resp.Proto, resp.StatusCode, len(body))
			if resp.ProtoMajor == 0 {
				t.Fatalf("no negotiated protocol")
			}
			_ = context.Background()
		})
	}
}
