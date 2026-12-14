package webui

import (
	"bytes"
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
	"frame-ancestors 'none'; object-src 'none'; require-trusted-types-for 'script'; trusted-types 'none'"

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

type asset struct {
	contentType string
	length      string
	body        []byte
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
		h.assets["/"+name] = asset{contentType: contentType, length: strconv.Itoa(len(body)), body: body}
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
	header.Set("Cache-Control", "public, max-age=31536000, immutable")
	header.Set("Content-Security-Policy", assetPolicy)
	setCommon(header)
	_, _ = w.Write(file.body)
}

func setCommon(header http.Header) {
	header.Set("X-Frame-Options", "DENY")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
}
