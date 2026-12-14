//go:build integration

package browser

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"testing"
	"time"
)

// Attack describes the requests a page of another origin makes against the management origin with the victim's
// browser: the cookie goes along wherever the browser would send it.
type Attack struct {
	// Target is the management origin.
	Target string
	// Writes are state-changing endpoints to POST to, by label; logout is always one of them.
	Writes map[string]string
	// Reads are JSON endpoints to read, by label; getSession is always one of them.
	Reads map[string]string
	// Streams are NDJSON endpoints to read, by label.
	Streams map[string]string
	// Frames are management pages to frame, by label.
	Frames map[string]string
}

// AttemptResult is what the attacking page's script saw for one attempt: an error, or the status, response type and
// body it could read.
type AttemptResult struct {
	Status int    `json:"status"`
	Type   string `json:"type"`
	Body   string `json:"body"`
	Error  string `json:"error"`
}

// Read reports whether the page got anything out of the answer: a status or a byte of the body.
func (r AttemptResult) Read() bool { return r.Status != 0 || r.Body != "" }

// HTML is the attacking page. Its script runs each attempt in turn and resolves window.__attack with the results;
// the frames load alongside.
func (a Attack) HTML(t testing.TB) string {
	t.Helper()
	config, err := json.Marshal(map[string]any{"target": a.Target, "writes": withDefault(a.Writes, "logout", "/api/v1/auth/logout"),
		"reads": withDefault(a.Reads, "getSession", "/api/v1/auth/session"), "streams": a.Streams})
	if err != nil {
		t.Fatal(err)
	}
	var frames strings.Builder
	for label, path := range a.Frames {
		frames.WriteString(`<iframe title="` + html.EscapeString(label) + `" src="` + html.EscapeString(a.Target+path) + `"></iframe>`)
	}
	logout := html.EscapeString(a.Target + "/api/v1/auth/logout")
	return `<!doctype html><html><head><meta charset="utf-8"><title>other origin</title></head><body>
<h1>other origin</h1>` + frames.String() + `
<iframe name="sink" title="form sink"></iframe>
<form id="form" method="POST" action="` + logout + `" target="sink" enctype="text/plain"><input name='{"a":"' value='"}'></form>
<script>
const config = ` + string(config) + `;
const results = {};
async function settle(name, request) {
  try {
    const response = await request;
    let body = "";
    try { body = (await response.text()).slice(0, 200); } catch (e) { body = ""; }
    results[name] = {status: response.status, type: response.type, body};
  } catch (e) {
    results[name] = {error: String(e)};
  }
}
const credentials = "include";
const web = {"X-Codename-Client": "web"};
window.__attack = (async () => {
  for (const [label, path] of Object.entries(config.writes)) {
    const url = config.target + path;
    await settle("POST " + label + " (simple)", fetch(url, {method: "POST", credentials, body: "{}"}));
    await settle("POST " + label + " (no-cors)", fetch(url, {method: "POST", credentials, mode: "no-cors", body: "{}"}));
    await settle("POST " + label + " (text/plain)", fetch(url, {method: "POST", credentials,
      headers: {"Content-Type": "text/plain"}, body: "{}"}));
    await settle("POST " + label + " (web headers, preflight)", fetch(url, {method: "POST", credentials,
      headers: {...web, "X-CSRF-Token": "guessed", "Content-Type": "application/json"}, body: "{}"}));
  }
  for (const [label, path] of Object.entries(config.reads)) {
    const url = config.target + path;
    await settle("GET " + label + " (cors)", fetch(url, {credentials}));
    await settle("GET " + label + " (no-cors)", fetch(url, {credentials, mode: "no-cors"}));
    await settle("GET " + label + " (web header, preflight)", fetch(url, {credentials, headers: web}));
  }
  for (const [label, path] of Object.entries(config.streams || {})) {
    const url = config.target + path;
    const accept = {"Accept": "application/x-ndjson"};
    await settle("stream " + label + " (cors)", fetch(url, {credentials, headers: accept}));
    await settle("stream " + label + " (no-cors)", fetch(url, {credentials, mode: "no-cors"}));
    await settle("stream " + label + " (web header, preflight)", fetch(url, {credentials, headers: {...accept, ...web}}));
  }
  await new Promise((resolve) => {
    const sink = document.querySelector("iframe[name=sink]");
    const timer = setTimeout(resolve, 5000);
    sink.addEventListener("load", () => { clearTimeout(timer); resolve(); }, {once: true});
    document.getElementById("form").submit();
  });
  return results;
})();
</script></body></html>`
}

func withDefault(values map[string]string, label, path string) map[string]string {
	merged := map[string]string{label: path}
	for k, v := range values {
		merged[k] = v
	}
	return merged
}

// Run opens the attacking page at url in a fresh page and returns what its script saw, once the browser has an outcome
// for every framed management page and for the form's POST.
func (a Attack) Run(t testing.TB, p *Page, url string) map[string]AttemptResult {
	t.Helper()
	p.Goto(t, url)
	results := map[string]AttemptResult{}
	p.Evaluate(t, "window.__attack", &results)
	p.Eventually(t, "the framed pages and the form POST to settle", 15*time.Second, func() (bool, string) {
		settled, pending := 0, []string{}
		for _, request := range p.Requests() {
			if request.Type != "Document" || !SameOrigin(request.URL, a.Target) {
				continue
			}
			if request.Finished {
				settled++
			} else {
				pending = append(pending, request.Method+" "+request.URL)
			}
		}
		return settled >= len(a.Frames)+1 && len(pending) == 0, fmt.Sprintf("%d settled, pending %v", settled, pending)
	})
	return results
}
