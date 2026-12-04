package campaigns

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MaxImageBytes keeps images within WhatsApp's limits for photos.
const MaxImageBytes = 5 << 20

var ErrUnsupportedImage = errors.New("only JPEG, PNG or WebP images up to 5 MB are supported")

var imageExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}

type Attachment struct {
	ID        int64  `json:"id"`
	FileName  string `json:"fileName"`
	MimeType  string `json:"mimeType"`
	Size      int64  `json:"size"`
	LocalPath string `json:"-"`
}

// SaveImage stores an uploaded image under <dir> (the data dir's
// attachments folder). The type is sniffed from the bytes, not trusted from
// the browser. It stays "temporary" (cleaned up by retention) until a
// campaign uses it.
func (s *Service) SaveImage(ctx context.Context, dir, fileName string, data []byte) (Attachment, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return Attachment{}, ErrUnsupportedImage
	}
	mime := http.DetectContentType(data)
	ext, ok := imageExt[mime]
	if !ok {
		return Attachment{}, ErrUnsupportedImage
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Attachment{}, err
	}
	rnd := make([]byte, 12)
	_, _ = rand.Read(rnd)
	path := filepath.Join(dir, hex.EncodeToString(rnd)+ext)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return Attachment{}, err
	}
	name := filepath.Base(strings.ReplaceAll(fileName, "\\", "/"))
	if name == "" || name == "." || name == "/" {
		name = "image" + ext
	}
	a := Attachment{FileName: name, MimeType: mime, Size: int64(len(data)), LocalPath: path}
	err := s.DB.QueryRowContext(ctx, `INSERT INTO attachments(file_name,mime_type,local_path,temporary,created_at)
		VALUES(?,?,?,1,?) RETURNING id`, a.FileName, a.MimeType, path, s.now()).Scan(&a.ID)
	if err != nil {
		_ = os.Remove(path)
	}
	return a, err
}

func (s *Service) GetAttachment(ctx context.Context, id int64) (Attachment, error) {
	var a Attachment
	err := s.DB.QueryRowContext(ctx, `SELECT id,file_name,mime_type,local_path FROM attachments WHERE id=?`, id).
		Scan(&a.ID, &a.FileName, &a.MimeType, &a.LocalPath)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err == nil {
		if st, serr := os.Stat(a.LocalPath); serr == nil {
			a.Size = st.Size()
		}
	}
	return a, err
}
