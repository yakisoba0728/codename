package webui

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

//go:embed dist.sha256
var embeddedHashes string

// nonceBytes is 144 bits; the base64 text has no padding.
const nonceBytes = 18

const policyTemplate = "default-src 'none'; script-src 'nonce-%[1]s' 'strict-dynamic'; style-src 'self' 'nonce-%[1]s'; " +
	"img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; " +
	"frame-ancestors 'none'; object-src 'none'; require-trusted-types-for 'script'"

// assetPolicy is all a script, stylesheet or font response needs: it is never
// a document, and it may not be framed.
const assetPolicy = "default-src 'none'; frame-ancestors 'none'"

const assetPrefix = "/assets/"

var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
}

// compressible lists the extensions worth gzipping; woff2 is already
// compressed and index.html carries a per-response nonce.
var compressible = map[string]bool{".js": true, ".css": true, ".txt": true}

type asset struct {
	contentType string
	length      string
	body        []byte
	// gzipBody is nil when the file is not compressible or gzip would not
	// make it smaller.
	gzipBody   []byte
	gzipLength string
}

// Handlers serves the bundle. Build it with New and mount Index on GET / and
// Asset on GET /assets/*.
type Handlers struct {
	// indexParts surround the nonce: the entry script tags carry
	// `nonce="` + part boundary + `"`.
	indexParts [][]byte
	assets     map[string]asset
	notFound   http.Handler
}

// New reads the embedded bundle. notFound answers every request for something
// the bundle does not hold.
func New(notFound http.Handler) (*Handlers, error) {
	return newFrom(embedded, "dist", notFound)
}

func newFrom(fsys fs.FS, root string, notFound http.Handler) (*Handlers, error) {
	sub, err := fs.Sub(fsys, root)
	if err != nil {
		return nil, err
	}
	h := &Handlers{assets: map[string]asset{}, notFound: notFound}
	err = fs.WalkDir(sub, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(sub, name)
		if err != nil {
			return err
		}
		contentType, ok := contentTypes[path.Ext(name)]
		if !ok {
			return fmt.Errorf("bundle file %s has no known content type", name)
		}
		if name == "index.html" {
			h.indexParts, err = splitIndex(body)
			return err
		}
		if !strings.HasPrefix(name, strings.TrimPrefix(assetPrefix, "/")) {
			return fmt.Errorf("bundle file %s is outside assets/", name)
		}
		file := asset{contentType: contentType, length: strconv.Itoa(len(body)), body: body}
		if compressible[path.Ext(name)] {
			if file.gzipBody, err = gzipSmaller(body); err != nil {
				return err
			}
			file.gzipLength = strconv.Itoa(len(file.gzipBody))
		}
		h.assets["/"+name] = file
		return nil
	})
	if err != nil {
		return nil, err
	}
	if h.indexParts == nil {
		return nil, errors.New("bundle has no index.html")
	}
	return h, nil
}

// gzipSmaller returns the gzip form of body, or nil when it is not smaller.
func gzipSmaller(body []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(body); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() >= len(body) {
		return nil, nil
	}
	return buf.Bytes(), nil
}

// acceptsGzip reports whether an Accept-Encoding value allows gzip: an
// explicit gzip entry decides, otherwise `*`; q=0 means not acceptable.
func acceptsGzip(values []string) bool {
	explicit, wildcard := -1, -1
	for _, value := range values {
		for _, item := range strings.Split(value, ",") {
			coding, params, _ := strings.Cut(item, ";")
			switch strings.ToLower(strings.TrimSpace(coding)) {
			case "gzip":
				explicit = codingWeight(params)
			case "*":
				wildcard = codingWeight(params)
			}
		}
	}
	if explicit >= 0 {
		return explicit > 0
	}
	return wildcard > 0
}

// codingWeight is 0 for an explicit q of zero, 1 otherwise. The q parameter
// is honored wherever it appears among the `;`-separated parameters.
func codingWeight(params string) int {
	for _, param := range strings.Split(params, ";") {
		key, q, ok := strings.Cut(param, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
			continue
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(q), 64); err == nil && f <= 0 {
			return 0
		}
	}
	return 1
}

// splitIndex cuts index.html at each entry <script> so the per-response nonce
// can be put into the tag. Every script must load by src and carry no nonce
// already: an inline script in the bundle is a build error (R-2).
func splitIndex(html []byte) ([][]byte, error) {
	const open = "<script"
	var parts [][]byte
	for {
		i := bytes.Index(html, []byte(open))
		if i < 0 {
			break
		}
		end := bytes.IndexByte(html[i:], '>')
		if end < 0 {
			return nil, errors.New("index.html has an unterminated <script> tag")
		}
		tag := html[i : i+end]
		if !bytes.Contains(tag, []byte(" src=")) || bytes.Contains(tag, []byte("nonce")) {
			return nil, errors.New("index.html: script must load by src and carry no nonce")
		}
		cut := i + len(open)
		parts = append(parts, append(html[:cut:cut], ` nonce="`...))
		html = html[cut:]
	}
	if len(parts) == 0 {
		return nil, errors.New("index.html has no entry script")
	}
	return append(parts, html), nil
}

func newNonce() (string, error) {
	var raw [nonceBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(raw[:]), nil
}

// Index serves index.html with a fresh nonce in the script tags and in the
// Content-Security-Policy of this response only.
func (h *Handlers) Index(w http.ResponseWriter, r *http.Request) {
	nonce, err := newNonce()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var page bytes.Buffer
	for i, part := range h.indexParts {
		page.Write(part)
		if i < len(h.indexParts)-1 {
			page.WriteString(nonce)
			page.WriteByte('"')
		}
	}
	header := w.Header()
	header.Set("Content-Type", contentTypes[".html"])
	header.Set("Content-Length", strconv.Itoa(page.Len()))
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", fmt.Sprintf(policyTemplate, nonce))
	setCommon(header)
	_, _ = w.Write(page.Bytes())
}

// Asset serves one file of the bundle by its exact hashed name. Anything else,
// including every path that is not literally a bundle file, is not found.
func (h *Handlers) Asset(w http.ResponseWriter, r *http.Request) {
	file, ok := h.assets[r.URL.Path]
	if !ok {
		h.notFound.ServeHTTP(w, r)
		return
	}
	header := w.Header()
	header.Set("Content-Type", file.contentType)
	header.Set("Content-Length", file.length)
	body := file.body
	if file.gzipBody != nil {
		header.Set("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Values("Accept-Encoding")) {
			header.Set("Content-Encoding", "gzip")
			header.Set("Content-Length", file.gzipLength)
			body = file.gzipBody
		}
	}
	header.Set("Cache-Control", "public, max-age=31536000, immutable")
	header.Set("Content-Security-Policy", assetPolicy)
	setCommon(header)
	_, _ = w.Write(body)
}

func setCommon(header http.Header) {
	header.Set("X-Frame-Options", "DENY")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
}
