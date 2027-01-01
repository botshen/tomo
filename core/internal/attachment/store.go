// Package attachment keeps the user-selected bytes out of room history,
// model transcripts, and the project's working tree.
package attachment

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"tomo.dev/core/internal/model"
)

const (
	MaxCount  = 8
	MaxFile   = 16 << 20
	MaxTotal  = 32 << 20
	maxPixels = 40_000_000
)

var (
	ErrLimit   = errors.New("每条消息最多 8 个附件，单个文件不超过 16 MB，合计不超过 32 MB")
	ErrImage   = errors.New("图片无法解码或尺寸过大，请换一张图片")
	ErrStore   = errors.New("无法保存附件，请检查 Tomo 数据目录和可用空间")
	ErrMissing = errors.New("附件不可用，请重新粘贴原文件")
)

// Upload is accepted only from an explicit local file submission. The client
// cannot ask the daemon to import a file from an arbitrary path.
type Upload struct {
	Name string
	Data []byte
}

func displayName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.In(c, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return c
	}, strings.ToValidUTF8(name, "")))
	if name == "." || name == ".." || name == "/" || name == "" {
		return "attachment"
	}
	if r := []rune(name); len(r) > 140 {
		name = string(r[:112]) + "…" + string(r[len(r)-24:])
	}
	return name
}

func describe(u Upload) (model.Attachment, []byte, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return model.Attachment{}, nil, ErrStore
	}
	a := model.Attachment{ID: hex.EncodeToString(id[:]), Name: displayName(u.Name), Size: int64(len(u.Data)), Type: http.DetectContentType(u.Data)}
	switch a.Type {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		config, _, err := image.DecodeConfig(bytes.NewReader(u.Data))
		if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > maxPixels/config.Height || config.Width > 32768 || config.Height > 32768 {
			return a, nil, ErrImage
		}
		a.Width, a.Height = config.Width, config.Height
		src, _, err := image.Decode(bytes.NewReader(u.Data))
		if err != nil {
			return a, nil, ErrImage
		}
		// Chat lists load only a small, inert preview. Opening it returns the
		// original snapshot, preserving resolution, animation and transparency.
		scale := min(1.0, 320.0/float64(max(a.Width, a.Height)))
		dst := image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(float64(a.Width)*scale))), max(1, int(math.Round(float64(a.Height)*scale)))))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		var thumb bytes.Buffer
		if err := png.Encode(&thumb, dst); err != nil {
			return a, nil, ErrImage
		}
		return a, thumb.Bytes(), nil
	case "application/pdf":
	default:
		a.Type = "application/octet-stream"
		if !bytes.ContainsRune(u.Data, 0) && utf8.Valid(u.Data) {
			a.Type = "text/plain"
		}
	}
	return a, nil, nil
}

// Filesystem names are entirely server-generated, including extensions.
func name(a model.Attachment, preview bool) string {
	if preview {
		return a.ID + ".thumb.png"
	}
	switch a.Type {
	case "image/png":
		return a.ID + ".png"
	case "image/jpeg":
		return a.ID + ".jpg"
	case "image/webp":
		return a.ID + ".webp"
	case "image/gif":
		return a.ID + ".gif"
	case "application/pdf":
		return a.ID + ".pdf"
	case "text/plain":
		return a.ID + ".txt"
	}
	return a.ID + ".bin"
}

func write(root *os.Root, file string, data []byte) error {
	f, err := root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if err != nil {
		_ = root.Remove(file)
	}
	return err
}

func Save(base string, inputs []Upload) ([]model.Attachment, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) > MaxCount {
		return nil, ErrLimit
	}
	total := 0
	for _, u := range inputs {
		total += len(u.Data)
		if len(u.Data) > MaxFile || total > MaxTotal {
			return nil, ErrLimit
		}
	}
	dir := filepath.Join(base, "attachments")
	if base == "" || os.MkdirAll(dir, 0700) != nil {
		return nil, ErrStore
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrStore
	}
	defer root.Close()
	var saved []model.Attachment
	for _, u := range inputs {
		a, thumb, err := describe(u)
		if err == nil {
			if write(root, name(a, false), u.Data) != nil {
				err = ErrStore
			} else {
				saved = append(saved, a)
				if thumb != nil && write(root, name(a, true), thumb) != nil {
					err = ErrStore
				}
			}
		}
		if err != nil {
			Discard(base, saved)
			return nil, err
		}
	}
	return saved, nil
}

// Discard is used only for snapshots whose message was rejected.
func Discard(base string, saved []model.Attachment) {
	if len(saved) == 0 || base == "" {
		return
	}
	root, err := os.OpenRoot(filepath.Join(base, "attachments"))
	if err != nil {
		return
	}
	defer root.Close()
	for _, a := range saved {
		_ = root.Remove(name(a, false))
		if a.Width > 0 {
			_ = root.Remove(name(a, true))
		}
	}
}

func Open(base string, a model.Attachment, preview bool) (*os.File, error) {
	if base == "" || len(a.ID) != 32 || preview && a.Width == 0 {
		return nil, ErrMissing
	}
	if _, err := hex.DecodeString(a.ID); err != nil {
		return nil, ErrMissing
	}
	root, err := os.OpenRoot(filepath.Join(base, "attachments"))
	if err != nil {
		return nil, ErrMissing
	}
	defer root.Close()
	f, err := root.Open(name(a, preview))
	if err != nil {
		return nil, ErrMissing
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !preview && st.Size() != a.Size || st.Size() > MaxFile {
		f.Close()
		return nil, ErrMissing
	}
	return f, nil
}

// Input is prepared outside the room lock for a single turn. The bytes and
// the private snapshot path are never serialized with the message.
type Input struct {
	model.Attachment
	Path string `json:"-"`
	Data []byte `json:"-"`
}

func Load(base string, a model.Attachment) (Input, error) {
	return LoadPrefix(base, a, a.Size)
}

// LoadPrefix checks the stored snapshot even for a path-only transport.
// Size is the original file length. Data only holds bytes used by this step.
func LoadPrefix(base string, a model.Attachment, limit int64) (Input, error) {
	if limit < 0 {
		return Input{}, ErrMissing
	}
	f, err := Open(base, a, false)
	if err != nil {
		return Input{}, err
	}
	defer f.Close()
	// Open verified a regular file of exactly a.Size, at most MaxFile.
	data := make([]byte, min(a.Size, limit))
	if _, err := io.ReadFull(f, data); err != nil {
		return Input{}, ErrMissing
	}
	return Input{Attachment: a, Path: f.Name(), Data: data}, nil
}
