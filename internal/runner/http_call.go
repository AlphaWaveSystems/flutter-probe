package runner

import (
	"bytes"
	"fmt"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
)

// maxCallFileBytes caps a file sent as a part of a multipart call.
const maxCallFileBytes = 64 << 20

// buildMultipart writes the parts of a multipart/form-data body in the order given and returns it with its Content-Type.
func buildMultipart(parts []parser.CallField) (*bytes.Buffer, string, error) {
	buf := &bytes.Buffer{}
	w := multipart.NewWriter(buf)
	for _, f := range parts {
		if !f.File {
			if err := w.WriteField(f.Name, f.Value); err != nil {
				return nil, "", err
			}
			continue
		}
		st, err := os.Stat(f.Value)
		if err != nil {
			return nil, "", fmt.Errorf("file %q: %w", f.Value, err)
		}
		if !st.Mode().IsRegular() {
			return nil, "", fmt.Errorf("file %q is not a regular file", f.Value)
		}
		if st.Size() > maxCallFileBytes {
			return nil, "", fmt.Errorf("file %q is %d bytes, more than the %d a call sends", f.Value, st.Size(), maxCallFileBytes)
		}
		data, err := os.ReadFile(f.Value)
		if err != nil {
			return nil, "", fmt.Errorf("file %q: %w", f.Value, err)
		}
		ct := mime.TypeByExtension(filepath.Ext(f.Value))
		if ct == "" {
			ct = "application/octet-stream"
		}
		hdr := textproto.MIMEHeader{}
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, quoteFormValue(f.Name), quoteFormValue(filepath.Base(f.Value))))
		hdr.Set("Content-Type", ct)
		pw, err := w.CreatePart(hdr)
		if err != nil {
			return nil, "", err
		}
		if _, err := pw.Write(data); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf, w.FormDataContentType(), nil
}

var formQuoter = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "")

func quoteFormValue(s string) string { return formQuoter.Replace(s) }
