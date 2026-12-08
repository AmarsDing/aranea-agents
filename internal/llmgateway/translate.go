package llmgateway

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultMaxBodyBytes caps decoded request bodies (32 MiB by default).
	DefaultMaxBodyBytes int64 = 32 << 20
)

var (
	// ErrPayloadTooLarge signals HTTP 413 mapped to request_too_large so CLIs trigger auto-compact.
	ErrPayloadTooLarge = errors.New("request body exceeds gateway size limit")
	// ErrUnsupportedEncoding signals HTTP 415.
	ErrUnsupportedEncoding = errors.New("unsupported content-encoding")
)

// ReadBoundedBody reads and optionally gunzips an HTTP request body, sanitizing
// invalid UTF-8 bytes into U+FFFD so strict upstream vendors never fail with 400.
func ReadBoundedBody(r *http.Request, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	var reader io.Reader = r.Body
	enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	switch enc {
	case "", "identity":
	case "gzip":
		// Bound raw compressed stream BEFORE gzip.NewReader so crafted FNAME/FCOMMENT headers cannot OOM (P2-15).
		gz, err := gzip.NewReader(io.LimitReader(r.Body, maxBytes+1))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = gz
	default:
		return nil, ErrUnsupportedEncoding
	}
	limited := io.LimitReader(reader, maxBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, ErrPayloadTooLarge
	}
	return SanitizeUTF8JSON(raw), nil
}

// SanitizeUTF8JSON replaces invalid UTF-8 byte sequences with U+FFFD.
func SanitizeUTF8JSON(b []byte) []byte {
	if utf8.Valid(b) {
		return b
	}
	return bytes.ToValidUTF8(b, []byte("\uFFFD"))
}

// DecodeRequest parses an incoming wire body in any of the 4 supported protocols.
func DecodeRequest(proto Protocol, body []byte, pathModel string) (*CanonicalRequest, error) {
	switch proto {
	case ProtoOpenAIChat:
		return decodeOpenAIChatRequest(body)
	case ProtoOpenAIResponses:
		return decodeOpenAIResponsesRequest(body)
	case ProtoAnthropic:
		return decodeAnthropicRequest(body)
	case ProtoGemini:
		return decodeGeminiRequest(body, pathModel)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", proto)
	}
}

// EncodeRequest serializes a CanonicalRequest into the target upstream wire format.
func EncodeRequest(proto Protocol, req *CanonicalRequest, upstreamModel string) ([]byte, error) {
	cp := *req
	if upstreamModel != "" {
		cp.Model = upstreamModel
	}
	switch proto {
	case ProtoOpenAIChat:
		return encodeOpenAIChatRequest(&cp)
	case ProtoOpenAIResponses:
		return encodeOpenAIResponsesRequest(&cp)
	case ProtoAnthropic:
		return encodeAnthropicRequest(&cp)
	case ProtoGemini:
		return encodeGeminiRequest(&cp)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", proto)
	}
}

// DecodeResponse parses a non-streaming upstream response into a CanonicalResponse.
func DecodeResponse(proto Protocol, body []byte) (*CanonicalResponse, error) {
	switch proto {
	case ProtoOpenAIChat:
		return decodeOpenAIChatResponse(body)
	case ProtoOpenAIResponses:
		return decodeOpenAIResponsesResponse(body)
	case ProtoAnthropic:
		return decodeAnthropicResponse(body)
	case ProtoGemini:
		return decodeGeminiResponse(body)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", proto)
	}
}

// EncodeResponse serializes a CanonicalResponse back into the caller's wire protocol.
func EncodeResponse(proto Protocol, resp *CanonicalResponse) ([]byte, error) {
	switch proto {
	case ProtoOpenAIChat:
		return encodeOpenAIChatResponse(resp)
	case ProtoOpenAIResponses:
		return encodeOpenAIResponsesResponse(resp)
	case ProtoAnthropic:
		return encodeAnthropicResponse(resp)
	case ProtoGemini:
		return encodeGeminiResponse(resp)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", proto)
	}
}

func extractContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func jsonRawOrEmptyObj(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return map[string]any{}
	}
	return v
}
