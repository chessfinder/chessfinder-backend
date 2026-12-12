package chessdotcom

import "net/http"

// UserAgent is sent on every chess.com call. The published API rejects Go's default agent.
const UserAgent = "chessfinder (contact: tigranohanyan777@gmail.com)"

func NewClient() *http.Client {
	return &http.Client{
		Transport: transport{base: http.DefaultTransport},
	}
}

type transport struct {
	base http.RoundTripper
}

func (t transport) RoundTrip(request *http.Request) (*http.Response, error) {
	cloned := request.Clone(request.Context())
	cloned.Header.Set("User-Agent", UserAgent)
	return t.base.RoundTrip(cloned)
}
