package attachment

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tomo.dev/core/internal/model"
)

func picture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 800, 300))
	img.Set(200, 80, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSnapshotUsesOnlyGeneratedPathsAndRealContent(t *testing.T) {
	dir := t.TempDir()
	data := picture(t)
	files, err := Save(dir, []Upload{
		{"../screens\\\u202esame.jpg", data},
		{"../../same.jpg", []byte("test text\n二")},
		{"../../.env", []byte{0, 4, 8}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if files[0].Name != "same.jpg" || files[0].Type != "image/png" || files[0].Width != 800 || files[0].Height != 300 || files[1].Type != "text/plain" || files[0].ID == files[1].ID || files[2].Type != "application/octet-stream" {
		t.Fatal(files)
	}
	copyOfFirst, err := Load(dir, files[0])
	if err != nil || !bytes.Equal(copyOfFirst.Data, data) || !filepath.IsAbs(copyOfFirst.Path) || strings.Contains(copyOfFirst.Path, "same.jpg") {
		t.Fatal(err, copyOfFirst.Path)
	}
	st, err := os.Stat(copyOfFirst.Path)
	if err != nil || st.Mode().Perm()&0077 != 0 {
		t.Fatal("file should be private")
	}
	thumb, err := Open(dir, files[0], true)
	if err != nil {
		t.Fatal(err)
	}
	defer thumb.Close()
	cfg, err := png.DecodeConfig(thumb)
	if err != nil || cfg.Width != 320 || cfg.Height != 120 {
		t.Fatal("unexpected preview dimensions", err)
	}
	if _, err := Open(dir, files[1], true); err == nil {
		t.Fatal("not an image")
	}
	if _, err := Open(dir, model.Attachment{ID: "../../../outside"}, false); err == nil {
		t.Fatal("accepted external path")
	}
	Discard(dir, files)
	if _, err := Load(dir, files[0]); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
}

func TestRejectedBatchDoesNotLeaveOrphans(t *testing.T) {
	dir := t.TempDir()
	for _, in := range [][]Upload{
		{{Name: "ok", Data: []byte("example")}, {Name: "corrupt", Data: picture(t)[:40]}},
		{{Name: "huge", Data: make([]byte, MaxFile+1)}},
		make([]Upload, MaxCount+1),
	} {
		if _, err := Save(dir, in); err == nil {
			t.Fatal("invalid batch accepted")
		}
		items, err := os.ReadDir(filepath.Join(dir, "attachments"))
		if err != nil || len(items) > 0 {
			t.Fatal("unclaimed files", items, err)
		}
	}
}
