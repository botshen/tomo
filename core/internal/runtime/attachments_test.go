package runtime

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"tomo.dev/core/internal/attachment"
	"tomo.dev/core/internal/model"
)

func TestNativeImageAndQuotedTextAcrossEngines(t *testing.T) {
	img := attachment.Input{Attachment: model.Attachment{Name: "screenshot.png", Width: 7, Type: "image/png"}, Path: "/local/private/unique.png", Data: []byte("binary image")}
	doc := attachment.Input{Attachment: model.Attachment{Name: "data.csv", Type: "text/plain"}, Path: "/local/private/id.txt", Data: []byte("some\nuser text")}
	req := Request{Prompt: "what is this?", Attachments: []attachment.Input{img, doc}}
	encoded := base64.StdEncoding.EncodeToString(img.Data)
	prompt := buildPrompt(req)
	if strings.Contains(prompt, encoded) || strings.Contains(prompt, "/local/private") || !strings.Contains(prompt, `some\nuser text`) || !strings.Contains(prompt, req.Prompt) {
		t.Fatal("prompt mixed text and binary")
	}
	for _, ollama := range []bool{false, true} {
		msg := chatUserMessage(req, ollama)
		b, err := json.Marshal(msg)
		if err != nil || strings.Contains(string(b), "/local/private") || strings.Count(string(b), encoded) != 1 || ollama != strings.Contains(string(b), `"images"`) || !ollama && !strings.Contains(string(b), "data:image/png;base64,") {
			t.Fatal("chat image transport", ollama)
		}
	}
	if parts := codexInputs(req, prompt); len(parts) != 2 || parts[1]["type"] != "localImage" || parts[1]["path"] != img.Path {
		t.Fatal("codex transport")
	}
	parts := acpInputs(req, prompt, true)
	wire, err := json.Marshal(parts)
	if err != nil || len(parts) != 2 || parts[1]["mimeType"] != img.Type || !strings.Contains(string(wire), `"data":"`+encoded+`"`) || len(acpInputs(req, prompt, false)) != 1 {
		t.Fatal("ACP should negotiate before sending images")
	}
	claude, err := claudeMessage(req)
	if err != nil || !strings.Contains(string(claude), `"media_type":"image/png"`) || !strings.Contains(string(claude), encoded) {
		t.Fatal("Claude image via stdin")
	}
	req.Attachments[1].Data = []byte(strings.Repeat("界", 90000))
	if p := buildPrompt(req); len(p) > 36000 || !strings.Contains(p, "[excerpt truncated]") {
		t.Fatal("unbounded document input", len(p))
	}
}

func TestTextPrefixKeepsFullCharactersAndIndicatesTruncation(t *testing.T) {
	for _, last := range []string{"a", "文", "�", "🌿"} {
		raw := strings.Repeat("t", textBudget-2) + last + "abcdef"
		doc := attachment.Input{Attachment: model.Attachment{
			Name: "large.txt", Type: "text/plain", Size: int64(len(raw)),
		}, Data: []byte(raw[:textBudget])}
		p := attachmentContext(Request{Attachments: []attachment.Input{doc}})
		doc.Data = []byte(raw)
		full := attachmentContext(Request{Attachments: []attachment.Input{doc}})
		if p != full || !strings.Contains(p, "[excerpt truncated]") || strings.Contains(p, `\x`) {
			t.Fatalf("incorrect text boundary for %q", last)
		}
	}
}

func BenchmarkEncodeImageRequest(b *testing.B) {
	photo := attachment.Input{
		Attachment: model.Attachment{Type: "image/png", Width: 2048, Name: "example.png", Size: 3 << 20},
		Data:       make([]byte, 3<<20),
	}
	req := Request{Prompt: "Read", Attachments: []attachment.Input{photo}}
	for _, engine := range []model.EngineKind{model.EngineACP, model.EngineClaude, model.EngineOllama, model.EngineOpenAI} {
		b.Run(string(engine), func(b *testing.B) {
			b.ReportAllocs()
			var data []byte
			var err error
			for b.Loop() {
				switch engine {
				case model.EngineACP:
					data, err = json.Marshal(acpInputs(req, req.Prompt, true))
				case model.EngineClaude:
					data, err = claudeMessage(req)
				default:
					data, err = json.Marshal(chatUserMessage(req, engine == model.EngineOllama))
				}
				if err != nil || len(data) < 4<<20 {
					b.Fatal("incomplete inline image", err)
				}
			}
		})
	}
}

func TestInlineFilesPreserveEveryByteOnTheWire(t *testing.T) {
	for _, n := range []int{1, 2, 3, 767, 768, 769, 8191} {
		pixels := make([]byte, n)
		for i := range pixels {
			pixels[i] = byte(255 - 7*i)
		}
		f := attachment.Input{Attachment: model.Attachment{Type: "image/png", Width: 1}, Data: pixels}
		req := Request{Attachments: []attachment.Input{f}}
		want := base64.StdEncoding.EncodeToString(pixels)
		if imageDataURL(f.Type, pixels) != "data:image/png;base64,"+want {
			t.Fatalf("incomplete encoding of %d bytes", n)
		}
		for _, v := range []any{acpInputs(req, "", true), chatUserMessage(req, true), chatUserMessage(req, false)} {
			data, err := json.Marshal(v)
			if err != nil || strings.Count(string(data), want) != 1 {
				t.Fatalf("changed %d-byte inline payload", n)
			}
		}
		req.Attachments[0].Attachment = model.Attachment{Type: "application/pdf"}
		data, err := claudeMessage(req)
		if err != nil || !strings.Contains(string(data), `"type":"document"`) || !strings.Contains(string(data), `"data":"`+want+`"`) {
			t.Fatal("missing PDF attachment")
		}
	}
}
