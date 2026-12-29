package rest

import (
	"io"
	"net/http"
)

// Response transfers one response body to a client reader. Do not retain
// the request, cookies, redirects or arbitrary server-supplied headers.
type Response struct {
	StatusCode int
	MediaType  string
	RetryAfter string
	Body       io.ReadCloser
}

// TakeResponse adapts the result of a generated client method. As with
// http.Client.Do, only success transfers ownership. The JSON or stream
// reader must close Body, including on status and decoding errors.
func TakeResponse(r *http.Response, err error) (Response, error) {
	if err != nil {
		return Response{}, err
	}
	if r == nil || r.Body == nil {
		return Response{}, ErrConnection
	}
	return Response{StatusCode: r.StatusCode, MediaType: r.Header.Get("Content-Type"), RetryAfter: r.Header.Get("Retry-After"), Body: r.Body}, nil
}
