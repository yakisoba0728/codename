//go:build integration

package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Canary is the page-level function a script payload calls if it ever runs. Payloads name it; a call is recorded and
// fails the test, whichever frame or page made it.
const Canary = "__codenameCanary"

// reportBinding carries the probe's observations out of the page.
const reportBinding = "__codenameReport"

// probe runs in every document before the page's own scripts. It reports each Content Security Policy and Trusted
// Types violation the document sees. The DevTools protocol installs it, so the page's own policy does not apply to it.
const probe = `(() => {
  const report = globalThis.` + reportBinding + `;
  if (typeof report !== "function") return;
  addEventListener("securitypolicyviolation", (e) => {
    report(JSON.stringify({kind: "violation", directive: e.effectiveDirective || e.violatedDirective,
      blocked: e.blockedURI, sample: e.sample, source: e.sourceFile, line: e.lineNumber, document: location.href}));
  }, true);
})();`

// Request is one request a page made, as the browser sent and saw it.
type Request struct {
	ID     string
	URL    string
	Method string
	// Type is the resource type: Document, Script, Fetch, XHR, Image, Stylesheet, Font, Preflight, Other.
	Type  string
	Frame string
	// Sent are the request headers the browser put on the wire (cookies and fetch metadata included), when it sent
	// the request at all.
	Sent textproto.MIMEHeader
	// Status and Received are the answer as the network saw it, also when the page itself was not allowed to read it.
	Status   int
	Received textproto.MIMEHeader
	MIME     string
	// Failed is the network error of a request that did not complete; Blocked says why the browser blocked it
	// (for example a CORS error), if it did.
	Failed   string
	Blocked  string
	Finished bool
	// Body is what arrived of a streamed answer, when the page captures streams.
	Body []byte
}

// Report is something the page reported that a test checks for: a policy violation, an uncaught exception, a
// console or log error, or a dialog a script opened.
type Report struct {
	Kind string
	Text string
}

func (r Report) String() string { return r.Kind + ": " + r.Text }

// Page is one tab (or one frame of another site inside a tab) attached through a protocol session.
type Page struct {
	b       *Browser
	session string
	target  string
	parent  *Page

	mu        sync.Mutex
	requests  map[string]*Request
	order     []*Request
	reports   []Report
	canaries  []string
	children  []*Page
	loads     map[string]chan struct{}
	capture   bool
	closed    bool
	childInfo targetInfo
}

type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	URL      string `json:"url"`
}

// NewPage opens a blank tab in the context.
func (c *Context) NewPage(t testing.TB) *Page {
	t.Helper()
	var created struct{ TargetID string }
	if err := c.b.call(t.Context(), "", "Target.createTarget",
		map[string]any{"url": "about:blank", "browserContextId": c.id}, &created); err != nil {
		t.Fatal(err)
	}
	var attached struct{ SessionID string }
	if err := c.b.call(t.Context(), "", "Target.attachToTarget",
		map[string]any{"targetId": created.TargetID, "flatten": true}, &attached); err != nil {
		t.Fatal(err)
	}
	p := c.b.page(attached.SessionID, created.TargetID, nil)
	if err := p.setUp(t.Context(), true); err != nil {
		t.Fatalf("set up page: %v", err)
	}
	t.Cleanup(func() { p.close() })
	return p
}

func (b *Browser) page(session, target string, parent *Page) *Page {
	p := &Page{b: b, session: session, target: target, parent: parent, requests: map[string]*Request{},
		loads: map[string]chan struct{}{}}
	b.mu.Lock()
	b.pages[session] = p
	b.mu.Unlock()
	return p
}

// setUp enables the domains the page records and installs the probe and the canary before any document loads.
func (p *Page) setUp(ctx context.Context, top bool) error {
	steps := []struct {
		method string
		params any
	}{
		{"Network.enable", map[string]any{}},
		{"Runtime.addBinding", map[string]any{"name": reportBinding}},
		{"Runtime.addBinding", map[string]any{"name": Canary}},
		{"Page.enable", nil},
		{"Page.setLifecycleEventsEnabled", map[string]any{"enabled": true}},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": probe, "runImmediately": true}},
		{"Runtime.enable", nil},
		{"Log.enable", nil},
		// Frames of other sites run in their own process; attach to them too, so their requests and reports count.
		{"Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}},
	}
	for _, step := range steps {
		if err := p.call(ctx, step.method, step.params, nil); err != nil {
			return err
		}
	}
	if !top {
		return p.call(ctx, "Runtime.runIfWaitingForDebugger", nil, nil)
	}
	return nil
}

func (p *Page) call(ctx context.Context, method string, params, result any) error {
	return p.b.call(ctx, p.session, method, params, result)
}

// Call sends a raw protocol command to the page's session.
func (p *Page) Call(t testing.TB, method string, params, result any) {
	t.Helper()
	if err := p.call(t.Context(), method, params, result); err != nil {
		t.Fatal(err)
	}
}

func (p *Page) close() {
	p.mu.Lock()
	closed := p.closed
	p.closed = true
	p.mu.Unlock()
	p.b.mu.Lock()
	closing := p.b.closing
	p.b.mu.Unlock()
	if !closed && !closing && p.parent == nil {
		_ = p.b.call(context.Background(), "", "Target.closeTarget", map[string]any{"targetId": p.target}, nil)
	}
}

// Close closes the tab.
func (p *Page) Close() { p.close() }

func (p *Page) request(id string) *Request {
	r, ok := p.requests[id]
	if !ok {
		r = &Request{ID: id}
		p.requests[id] = r
		p.order = append(p.order, r)
	}
	return r
}

func (p *Page) report(kind, text string) {
	p.mu.Lock()
	p.reports = append(p.reports, Report{kind, text})
	p.mu.Unlock()
}

//nolint:gocognit // One switch over the protocol events the page records; splitting it hides the mapping.
func (p *Page) event(method string, params json.RawMessage) {
	switch method {
	case "Network.requestWillBeSent":
		var e struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			FrameID   string `json:"frameId"`
			Request   struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"request"`
			RedirectResponse *struct {
				Status  int               `json:"status"`
				Headers map[string]string `json:"headers"`
			} `json:"redirectResponse"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		if previous, ok := p.requests[e.RequestID]; ok && e.RedirectResponse != nil {
			// A redirect keeps the request ID; the hop that answered with it becomes its own entry.
			previous.ID = e.RequestID + "#redirect"
			previous.Status, previous.Received, previous.Finished = e.RedirectResponse.Status, header(e.RedirectResponse.Headers), true
			delete(p.requests, e.RequestID)
		}
		r := p.request(e.RequestID)
		r.URL, r.Method, r.Type, r.Frame = e.Request.URL, e.Request.Method, e.Type, e.FrameID
		if r.Sent == nil {
			r.Sent = header(e.Request.Headers)
		}
		p.mu.Unlock()
	case "Network.requestWillBeSentExtraInfo":
		var e struct {
			RequestID string            `json:"requestId"`
			Headers   map[string]string `json:"headers"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		p.request(e.RequestID).Sent = header(e.Headers)
		p.mu.Unlock()
	case "Network.responseReceived":
		var e struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Response  struct {
				URL      string            `json:"url"`
				Status   int               `json:"status"`
				Headers  map[string]string `json:"headers"`
				MIMEType string            `json:"mimeType"`
			} `json:"response"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		r := p.request(e.RequestID)
		if r.URL == "" {
			r.URL = e.Response.URL
		}
		if r.Type == "" {
			r.Type = e.Type
		}
		r.Status, r.MIME = e.Response.Status, e.Response.MIMEType
		if r.Received == nil {
			r.Received = header(e.Response.Headers)
		}
		capture := p.capture && e.Response.MIMEType == "application/x-ndjson"
		p.mu.Unlock()
		if capture {
			go p.stream(e.RequestID)
		}
	case "Network.responseReceivedExtraInfo":
		var e struct {
			RequestID  string            `json:"requestId"`
			StatusCode int               `json:"statusCode"`
			Headers    map[string]string `json:"headers"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		r := p.request(e.RequestID)
		r.Received = header(e.Headers)
		if e.StatusCode != 0 {
			r.Status = e.StatusCode
		}
		p.mu.Unlock()
	case "Network.dataReceived":
		var e struct {
			RequestID string `json:"requestId"`
			Data      string `json:"data"`
		}
		if json.Unmarshal(params, &e) != nil || e.Data == "" {
			return
		}
		data, err := base64.StdEncoding.DecodeString(e.Data)
		if err != nil {
			return
		}
		p.mu.Lock()
		r := p.request(e.RequestID)
		r.Body = append(r.Body, data...)
		p.mu.Unlock()
	case "Network.loadingFinished":
		var e struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		p.request(e.RequestID).Finished = true
		p.mu.Unlock()
	case "Network.loadingFailed":
		var e struct {
			RequestID       string `json:"requestId"`
			Type            string `json:"type"`
			ErrorText       string `json:"errorText"`
			BlockedReason   string `json:"blockedReason"`
			CorsErrorStatus *struct {
				CorsError string `json:"corsError"`
			} `json:"corsErrorStatus"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		p.mu.Lock()
		r := p.request(e.RequestID)
		r.Failed, r.Finished = e.ErrorText, true
		if r.Type == "" {
			r.Type = e.Type
		}
		r.Blocked = e.BlockedReason
		if e.CorsErrorStatus != nil && e.CorsErrorStatus.CorsError != "" {
			r.Blocked = strings.Trim(r.Blocked+" cors:"+e.CorsErrorStatus.CorsError, " ")
		}
		p.mu.Unlock()
	case "Runtime.bindingCalled":
		var e struct {
			Name    string `json:"name"`
			Payload string `json:"payload"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		switch e.Name {
		case Canary:
			p.mu.Lock()
			p.canaries = append(p.canaries, e.Payload)
			p.mu.Unlock()
		case reportBinding:
			var observed map[string]any
			if json.Unmarshal([]byte(e.Payload), &observed) == nil {
				kind, _ := observed["kind"].(string)
				delete(observed, "kind")
				text, _ := json.Marshal(observed)
				p.report(kind, string(text))
			}
		}
	case "Runtime.exceptionThrown":
		var e struct {
			ExceptionDetails struct {
				Text      string `json:"text"`
				URL       string `json:"url"`
				Exception *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		text := e.ExceptionDetails.Text
		if e.ExceptionDetails.Exception != nil {
			text += " " + e.ExceptionDetails.Exception.Description
		}
		p.report("exception", text+" at "+e.ExceptionDetails.URL)
	case "Log.entryAdded":
		var e struct {
			Entry struct {
				Source string `json:"source"`
				Level  string `json:"level"`
				Text   string `json:"text"`
				URL    string `json:"url"`
			} `json:"entry"`
		}
		if json.Unmarshal(params, &e) != nil || e.Entry.Level != "error" {
			return
		}
		p.report("log:"+e.Entry.Source, e.Entry.Text+" "+e.Entry.URL)
	case "Page.javascriptDialogOpening":
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(params, &e)
		p.report("dialog", e.Message)
		go func() {
			_ = p.call(context.Background(), "Page.handleJavaScriptDialog", map[string]any{"accept": false}, nil)
		}()
	case "Page.lifecycleEvent":
		var e struct {
			LoaderID string `json:"loaderId"`
			Name     string `json:"name"`
		}
		if json.Unmarshal(params, &e) != nil || e.Name != "load" {
			return
		}
		p.mu.Lock()
		if done, ok := p.loads[e.LoaderID]; ok {
			close(done)
			delete(p.loads, e.LoaderID)
		} else {
			// The load may be reported before navigate answers with its loader.
			closed := make(chan struct{})
			close(closed)
			p.loads[e.LoaderID] = closed
		}
		p.mu.Unlock()
	case "Target.attachedToTarget":
		var e struct {
			SessionID  string     `json:"sessionId"`
			TargetInfo targetInfo `json:"targetInfo"`
		}
		if json.Unmarshal(params, &e) != nil {
			return
		}
		child := p.b.page(e.SessionID, e.TargetInfo.TargetID, p)
		child.childInfo = e.TargetInfo
		p.mu.Lock()
		child.capture = p.capture
		p.children = append(p.children, child)
		p.mu.Unlock()
		go func() {
			if err := child.setUp(context.Background(), false); err != nil {
				child.report("setup", err.Error())
			}
		}()
	case "Target.targetInfoChanged", "Target.detachedFromTarget":
	}
}

// stream asks the browser to hand over a streamed answer's bytes as they arrive (for NDJSON).
func (p *Page) stream(id string) {
	var buffered struct {
		BufferedData string `json:"bufferedData"`
	}
	if err := p.call(context.Background(), "Network.streamResourceContent", map[string]any{"requestId": id}, &buffered); err != nil {
		return
	}
	if data, err := base64.StdEncoding.DecodeString(buffered.BufferedData); err == nil && len(data) > 0 {
		p.mu.Lock()
		r := p.request(id)
		r.Body = append(data, r.Body...)
		p.mu.Unlock()
	}
}

// CaptureStreams makes the page keep the bytes of every NDJSON answer it reads from now on.
func (p *Page) CaptureStreams() {
	p.mu.Lock()
	p.capture = true
	p.mu.Unlock()
}

func header(values map[string]string) textproto.MIMEHeader {
	h := textproto.MIMEHeader{}
	for name, value := range values {
		// Raw headers join repeated fields with a newline.
		for line := range strings.SplitSeq(value, "\n") {
			h.Add(textproto.CanonicalMIMEHeaderKey(name), line)
		}
	}
	return h
}

func cloneHeader(h textproto.MIMEHeader) textproto.MIMEHeader {
	if h == nil {
		return nil
	}
	cloned := make(textproto.MIMEHeader, len(h))
	for name, values := range h {
		cloned[name] = slices.Clone(values)
	}
	return cloned
}

// Requests returns every request of the page and of the frames of other sites inside it, in the order they started.
func (p *Page) Requests() []Request {
	p.mu.Lock()
	requests := make([]Request, 0, len(p.order))
	for _, r := range p.order {
		copied := *r
		copied.Sent, copied.Received, copied.Body = cloneHeader(r.Sent), cloneHeader(r.Received), bytes.Clone(r.Body)
		requests = append(requests, copied)
	}
	children := slices.Clone(p.children)
	p.mu.Unlock()
	for _, child := range children {
		requests = append(requests, child.Requests()...)
	}
	return requests
}

// Reports returns what the page and its frames of other sites reported.
func (p *Page) Reports() []Report {
	p.mu.Lock()
	reports := slices.Clone(p.reports)
	children := slices.Clone(p.children)
	p.mu.Unlock()
	for _, child := range children {
		reports = append(reports, child.Reports()...)
	}
	return reports
}

// Canaries returns the canary calls of the page and its frames of other sites.
func (p *Page) Canaries() []string {
	p.mu.Lock()
	calls := slices.Clone(p.canaries)
	children := slices.Clone(p.children)
	p.mu.Unlock()
	for _, child := range children {
		calls = append(calls, child.Canaries()...)
	}
	return calls
}

// Frames returns the frames of other sites the browser attached inside the page, with the URL each was created for.
func (p *Page) Frames() []FrameTarget {
	p.mu.Lock()
	defer p.mu.Unlock()
	frames := make([]FrameTarget, 0, len(p.children))
	for _, child := range p.children {
		frames = append(frames, FrameTarget{Type: child.childInfo.Type, URL: child.childInfo.URL, page: child})
	}
	return frames
}

// FrameTarget is a frame of another site inside a page.
type FrameTarget struct {
	Type, URL string
	page      *Page
}

// Page is the frame's own session.
func (f FrameTarget) Page() *Page { return f.page }

// Goto navigates the page and waits until the new document has loaded (or, for a change of the fragment only, until
// the page is at the new address).
func (p *Page) Goto(t testing.TB, url string) {
	t.Helper()
	var navigated struct {
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if err := p.call(t.Context(), "Page.navigate", map[string]any{"url": url}, &navigated); err != nil {
		t.Fatal(err)
	}
	if navigated.ErrorText != "" {
		t.Fatalf("navigate to %s: %s", url, navigated.ErrorText)
	}
	if navigated.LoaderID == "" {
		p.Eventually(t, "the page to be at "+url, 10*time.Second, func() (bool, string) {
			var href string
			p.Evaluate(t, "location.href", &href)
			return href == url, href
		})
		return
	}
	p.mu.Lock()
	done, ok := p.loads[navigated.LoaderID]
	if !ok {
		done = make(chan struct{})
		p.loads[navigated.LoaderID] = done
	}
	p.mu.Unlock()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatalf("%s did not load", url)
	}
}

// Evaluate runs a script expression in the page (awaiting a promise) and decodes its JSON value into out.
func (p *Page) Evaluate(t testing.TB, expression string, out any) {
	t.Helper()
	if err := p.evaluate(t.Context(), expression, out); err != nil {
		t.Fatal(err)
	}
}

func (p *Page) evaluate(ctx context.Context, expression string, out any) error {
	var reply struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := p.call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "awaitPromise": true,
		"returnByValue": true, "userGesture": true}, &reply); err != nil {
		return err
	}
	if reply.ExceptionDetails != nil {
		text := reply.ExceptionDetails.Text
		if reply.ExceptionDetails.Exception != nil {
			text = reply.ExceptionDetails.Exception.Description
		}
		return fmt.Errorf("evaluate %.80q: %s", expression, text)
	}
	if out == nil || len(reply.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(reply.Result.Value, out)
}

// Eventually polls check until it holds or the timeout passes; detail describes the last state for the failure.
func (p *Page) Eventually(t testing.TB, what string, timeout time.Duration, check func() (bool, string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ok, detail := check()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s; last: %s", timeout, what, detail)
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-t.Context().Done():
			t.Fatalf("test ended while waiting for %s", what)
		}
	}
}

// Text is the page's rendered text (innerText of the body).
func (p *Page) Text(t testing.TB) string {
	t.Helper()
	var text string
	p.Evaluate(t, `document.body ? document.body.innerText : ""`, &text)
	return text
}

// Shows reports whether the rendered page shows text (in the body's innerText) within the timeout.
func (p *Page) Shows(t testing.TB, text string, timeout time.Duration) bool {
	t.Helper()
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(timeout)
	for {
		var shown bool
		err := p.evaluate(t.Context(), `!!document.body && document.body.innerText.includes(`+string(quoted)+`)`, &shown)
		if err == nil && shown {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-t.Context().Done():
			return false
		}
	}
}

// WaitText waits until the rendered page shows text.
func (p *Page) WaitText(t testing.TB, text string) {
	t.Helper()
	if !p.Shows(t, text, 20*time.Second) {
		t.Fatalf("the page did not show %q; it shows: %s", text, truncate(p.Text(t)))
	}
}

func truncate(text string) string {
	if len(text) > 1200 {
		return text[:1200] + "…"
	}
	return text
}

// Node is an element found in the accessibility tree.
type Node struct {
	Role     string
	Name     string
	Disabled bool
	backend  int64
}

// Query returns the nodes of the page's accessibility tree with the role and accessible name (exact match; an empty
// name matches any).
func (p *Page) Query(t testing.TB, role, name string) []Node {
	t.Helper()
	nodes, err := p.query(t.Context(), role, name)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

func (p *Page) query(ctx context.Context, role, name string) ([]Node, error) {
	var document struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	if err := p.call(ctx, "Runtime.evaluate", map[string]any{"expression": "document"}, &document); err != nil {
		return nil, err
	}
	params := map[string]any{"objectId": document.Result.ObjectID, "role": role}
	if name != "" {
		params["accessibleName"] = name
	}
	var reply struct {
		Nodes []struct {
			Ignored bool `json:"ignored"`
			Role    struct {
				Value string `json:"value"`
			} `json:"role"`
			Name struct {
				Value string `json:"value"`
			} `json:"name"`
			Backend    int64 `json:"backendDOMNodeId"`
			Properties []struct {
				Name  string `json:"name"`
				Value struct {
					Value any `json:"value"`
				} `json:"value"`
			} `json:"properties"`
		} `json:"nodes"`
	}
	err := p.call(ctx, "Accessibility.queryAXTree", params, &reply)
	_ = p.call(ctx, "Runtime.releaseObject", map[string]any{"objectId": document.Result.ObjectID}, nil)
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, 0, len(reply.Nodes))
	for _, n := range reply.Nodes {
		if n.Ignored || n.Backend == 0 {
			continue
		}
		node := Node{Role: n.Role.Value, Name: n.Name.Value, backend: n.Backend}
		for _, property := range n.Properties {
			if property.Name == "disabled" && property.Value.Value == true {
				node.Disabled = true
			}
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

// Wait waits until exactly one enabled node with the role and accessible name is in the tree and returns it.
func (p *Page) Wait(t testing.TB, role, name string) Node {
	t.Helper()
	var found Node
	p.Eventually(t, fmt.Sprintf("one enabled %s named %q", role, name), 20*time.Second, func() (bool, string) {
		nodes, err := p.query(t.Context(), role, name)
		if err != nil {
			return false, err.Error()
		}
		if len(nodes) == 1 && !nodes[0].Disabled {
			found = nodes[0]
			return true, ""
		}
		return false, fmt.Sprintf("%d matching nodes; page: %s", len(nodes), truncate(p.Text(t)))
	})
	return found
}

// Do calls a function on the element behind the node: `function () { ... }` with the element as this, and decodes
// its JSON return value into out.
func (p *Page) Do(t testing.TB, node Node, function string, out any) {
	t.Helper()
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	p.Call(t, "DOM.resolveNode", map[string]any{"backendNodeId": node.backend}, &resolved)
	defer func() {
		_ = p.call(context.Background(), "Runtime.releaseObject", map[string]any{"objectId": resolved.Object.ObjectID}, nil)
	}()
	var reply struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	p.Call(t, "Runtime.callFunctionOn", map[string]any{"objectId": resolved.Object.ObjectID, "functionDeclaration": function,
		"returnByValue": true, "awaitPromise": true, "userGesture": true}, &reply)
	if reply.ExceptionDetails != nil {
		t.Fatalf("%s on %s %q: %s", function, node.Role, node.Name, reply.ExceptionDetails.Text)
	}
	if out != nil && len(reply.Result.Value) > 0 {
		if err := json.Unmarshal(reply.Result.Value, out); err != nil {
			t.Fatal(err)
		}
	}
}

// Click waits for the one enabled node with the role and name and clicks it.
func (p *Page) Click(t testing.TB, role, name string) {
	t.Helper()
	node := p.Wait(t, role, name)
	p.Do(t, node, `function () { this.scrollIntoView({block: "center"}); this.click(); }`, nil)
}

// Fill types text into the one text box with the accessible name (its label), replacing what it held. It types as
// a keyboard would, so the page sees the same input events.
func (p *Page) Fill(t testing.TB, label, text string) {
	t.Helper()
	node := p.Wait(t, "textbox", label)
	p.Do(t, node, `function () { this.focus(); this.select(); }`, nil)
	if text == "" {
		p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Backspace", "code": "Backspace",
			"windowsVirtualKeyCode": 8}, nil)
		p.Call(t, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Backspace", "code": "Backspace",
			"windowsVirtualKeyCode": 8}, nil)
		return
	}
	p.Call(t, "Input.insertText", map[string]any{"text": text}, nil)
}

// Fetch runs fetch(url, init) in the page and returns the status, the body the page could read, and the error the
// page saw (for example a CORS refusal). init is a JSON object of fetch options.
func (p *Page) Fetch(t testing.TB, url string, init map[string]any) FetchResult {
	t.Helper()
	encodedURL, err := json.Marshal(url)
	if err != nil {
		t.Fatal(err)
	}
	encodedInit, err := json.Marshal(init)
	if err != nil {
		t.Fatal(err)
	}
	var result FetchResult
	p.Evaluate(t, `fetch(`+string(encodedURL)+`, `+string(encodedInit)+`).then(
  async (r) => ({status: r.status, type: r.type, body: await r.text()}),
  (e) => ({error: String(e)}))`, &result)
	return result
}

// FetchResult is what a page's fetch saw.
type FetchResult struct {
	Status int    `json:"status"`
	Type   string `json:"type"`
	Body   string `json:"body"`
	Error  string `json:"error"`
}
