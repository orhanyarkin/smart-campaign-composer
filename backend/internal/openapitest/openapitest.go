// Package openapitest checks the api's answers against its OpenAPI document,
// backend/api/openapi.yaml (D-27, NFR-OPS-06). Only tests import it, so kin-openapi never
// reaches a binary.
//
// An exchange matches the document when:
//   - its request matches an operation, found as http.ServeMux finds the api's routes;
//     a request that matches none must get the router's own 404 or 405 envelope;
//   - the operation lists the answer's status, and the answer's headers and body match
//     what the document gives for that status; a stream's events must be the ones its
//     x-events lists, each with a data that matches its schema;
//   - when the answer is a success or a redirect, the request matches the operation
//     too: whatever the code accepts, the document must allow. A refused request is
//     not checked, since tests send malformed requests on purpose.
package openapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/orhanyarkin/smart-campaign-composer/backend/api"
)

// eventsKey lists a stream's events on its media type: event name -> component schema.
const eventsKey = "x-events"

type operation struct {
	path      string // the document's path template, such as /api/campaigns/{id}
	method    string
	item      *openapi3.PathItem
	op        *openapi3.Operation
	paramKeys []string
}

type document struct {
	doc *openapi3.T
	// mux finds the operation of a request with the api's own routing rules.
	mux *http.ServeMux
	ops map[string]operation // by ServeMux pattern
}

var (
	loadOnce sync.Once
	loaded   *document
	errLoad  error
)

func init() {
	// The bodies that are not JSON: the document gives them as strings.
	openapi3filter.RegisterBodyDecoder("text/event-stream", openapi3filter.FileBodyDecoder)
	openapi3filter.RegisterBodyDecoder("text/html", openapi3filter.FileBodyDecoder)
	// kin-openapi asserts only the formats it knows; these are the document's others.
	openapi3.DefineStringFormatValidator("uuid", openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForUUIDOfRFC4122))
	openapi3.DefineStringFormatValidator("uri", openapi3.NewCallbackValidator(func(s string) error {
		if u, err := url.Parse(s); err != nil || !u.IsAbs() || u.Host == "" {
			return fmt.Errorf("%q is not an absolute URI", s)
		}
		return nil
	}))
}

func load() (*document, error) {
	loadOnce.Do(func() { loaded, errLoad = parse(api.OpenAPI) })
	return loaded, errLoad
}

func parse(raw []byte) (*document, error) {
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		return nil, fmt.Errorf("loading the document: %w", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("the document is not valid OpenAPI: %w", err)
	}
	d := &document{doc: doc, mux: http.NewServeMux(), ops: map[string]operation{}}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			pattern := method + " " + path
			o := operation{path: path, method: method, item: item, op: op}
			for _, p := range append(slices.Clone(item.Parameters), op.Parameters...) {
				if p.Value != nil && p.Value.In == openapi3.ParameterInPath {
					o.paramKeys = append(o.paramKeys, p.Value.Name)
				}
			}
			if err := checkEvents(doc, pattern, op); err != nil {
				return nil, err
			}
			d.ops[pattern] = o
			d.mux.HandleFunc(pattern, func(_ http.ResponseWriter, r *http.Request) {
				if m, ok := r.Context().Value(matchKey{}).(*match); ok {
					m.pattern = r.Pattern
					m.params = map[string]string{}
					for _, k := range o.paramKeys {
						m.params[k] = r.PathValue(k)
					}
				}
			})
		}
	}
	return d, nil
}

// checkEvents makes sure every event a stream lists names a schema of the document.
func checkEvents(doc *openapi3.T, pattern string, op *openapi3.Operation) error {
	for status, resp := range op.Responses.Map() {
		if resp.Value == nil {
			continue
		}
		for ct, mt := range resp.Value.Content {
			events, err := eventSchemas(mt)
			if err != nil {
				return fmt.Errorf("%s %s %s: %w", pattern, status, ct, err)
			}
			for name, schema := range events {
				if doc.Components.Schemas[schema] == nil {
					return fmt.Errorf("%s %s: event %q names %q, which is not a schema of the document", pattern, status, name, schema)
				}
			}
		}
	}
	return nil
}

func eventSchemas(mt *openapi3.MediaType) (map[string]string, error) {
	raw, ok := mt.Extensions[eventsKey]
	if !ok {
		return nil, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a map", eventsKey)
	}
	out := make(map[string]string, len(m))
	for name, v := range m {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("%s.%s is not a schema name", eventsKey, name)
		}
		out[name] = s
	}
	return out, nil
}

type matchKey struct{}

type match struct {
	pattern string
	params  map[string]string
}

// find returns the operation of a request, as the api's ServeMux would route it. The
// router's own answer is thrown away.
func (d *document) find(r *http.Request) (operation, map[string]string, bool) {
	m := &match{}
	probe := r.Clone(context.WithValue(context.Background(), matchKey{}, m))
	probe.Body = http.NoBody
	d.mux.ServeHTTP(httptest.NewRecorder(), probe)
	if m.pattern == "" {
		return operation{}, nil, false
	}
	return d.ops[m.pattern], m.params, true
}

// Operations returns every operation of the document as a ServeMux pattern, such as
// "GET /api/campaigns/{id}", sorted.
func Operations() ([]string, error) {
	d, err := load()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(d.ops))
	for p := range d.ops {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

// Operation returns the operation of a request as a ServeMux pattern, or "" when the
// document has none for it.
func Operation(r *http.Request) (string, error) {
	d, err := load()
	if err != nil {
		return "", err
	}
	o, _, ok := d.find(r)
	if !ok {
		return "", nil
	}
	return o.method + " " + o.path, nil
}

// Exchange is one request and the answer it got.
type Exchange struct {
	// Request carries the method, the URL and the headers as they were sent; its body
	// is not read.
	Request     *http.Request
	RequestBody []byte
	Status      int
	Header      http.Header
	Body        []byte
}

// Check reports how an exchange differs from the document, or nil.
func Check(ex Exchange) error {
	d, err := load()
	if err != nil {
		return err
	}
	o, params, ok := d.find(ex.Request)
	if !ok {
		return d.checkUnrouted(ex)
	}
	opts := &openapi3filter.Options{
		IncludeResponseStatus: true,
		MultiError:            true,
		AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
	}
	req := ex.Request.Clone(context.Background())
	req.Body = io.NopCloser(bytes.NewReader(ex.RequestBody))
	in := &openapi3filter.RequestValidationInput{
		Request:    req,
		PathParams: params,
		Route:      &routers.Route{Spec: d.doc, Path: o.path, PathItem: o.item, Method: o.method, Operation: o.op},
		Options:    opts,
	}
	var errs []error
	if ex.Status >= 200 && ex.Status < 400 {
		if err := openapi3filter.ValidateRequest(context.Background(), in); err != nil {
			errs = append(errs, fmt.Errorf("the request, which the api accepted, does not match the document: %w", err))
		}
	}
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: in,
		Status:                 ex.Status,
		Header:                 ex.Header,
		Body:                   io.NopCloser(bytes.NewReader(ex.Body)),
		Options:                opts,
	}
	if err := openapi3filter.ValidateResponse(context.Background(), out); err != nil {
		errs = append(errs, fmt.Errorf("the answer does not match the document: %w", err))
	} else if err := d.checkEvents(o, ex); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// checkUnrouted accepts only the router's own answers for a request that matches no
// operation: 404 not_found, or 405 method_not_allowed, in the error envelope.
func (d *document) checkUnrouted(ex Exchange) error {
	want := map[int]string{http.StatusNotFound: "not_found", http.StatusMethodNotAllowed: "method_not_allowed"}[ex.Status]
	if want == "" {
		return fmt.Errorf("%s %s matches no operation of the document, and got %d instead of the router's 404 or 405",
			ex.Request.Method, ex.Request.URL.Path, ex.Status)
	}
	var v any
	if err := json.Unmarshal(ex.Body, &v); err != nil {
		return fmt.Errorf("the %d of an unknown route is not JSON: %w", ex.Status, err)
	}
	if err := d.doc.Components.Schemas["Error"].Value.VisitJSON(v, openapi3.EnableJSONSchema2020()); err != nil {
		return fmt.Errorf("the %d of an unknown route is not the error envelope: %w", ex.Status, err)
	}
	if code, _ := v.(map[string]any)["code"].(string); code != want {
		return fmt.Errorf("the %d of an unknown route has code %q, want %q", ex.Status, code, want)
	}
	return nil
}

// checkEvents checks each complete event of a stream against the schema its x-events
// gives for the event's name. An event cut off at the end, by a client that went away,
// is not checked.
func (d *document) checkEvents(o operation, ex Exchange) error {
	ct := ex.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/event-stream") {
		return nil
	}
	resp := o.op.Responses.Status(ex.Status)
	if resp == nil || resp.Value == nil || resp.Value.Content.Get("text/event-stream") == nil {
		return nil // ValidateResponse already reported it
	}
	events, err := eventSchemas(resp.Value.Content.Get("text/event-stream"))
	if err != nil {
		return err
	}
	var errs []error
	text := strings.ReplaceAll(string(ex.Body), "\r\n", "\n")
	blocks := strings.Split(text, "\n\n")
	for i, block := range blocks[:len(blocks)-1] { // the last piece has no blank line after it
		name, data := "message", []string(nil)
		for line := range strings.SplitSeq(block, "\n") {
			switch {
			case line == "", strings.HasPrefix(line, ":"), strings.HasPrefix(line, "retry:"), strings.HasPrefix(line, "id:"):
			case strings.HasPrefix(line, "event:"):
				name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			default:
				errs = append(errs, fmt.Errorf("event %d: line %q is not an event stream field", i, line))
			}
		}
		if data == nil {
			continue // a comment or a retry
		}
		schema, ok := events[name]
		if !ok {
			errs = append(errs, fmt.Errorf("event %d: %q is not an event the document lists", i, name))
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &v); err != nil {
			errs = append(errs, fmt.Errorf("event %d (%s): its data is not JSON: %w", i, name, err))
			continue
		}
		if err := d.doc.Components.Schemas[schema].Value.VisitJSON(v, openapi3.EnableJSONSchema2020()); err != nil {
			errs = append(errs, fmt.Errorf("event %d (%s): its data does not match %s: %w", i, name, schema, err))
		}
	}
	return errors.Join(errs...)
}

// Handler serves h and checks every exchange against the document once h has answered;
// a mismatch fails t. The answer streams through unchanged, so streams still arrive
// event by event.
func Handler(t testing.TB, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		if r.Body != nil {
			var err error
			if body, err = io.ReadAll(r.Body); err != nil {
				t.Errorf("openapitest: reading the request body: %v", err)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		sent := r.Clone(context.WithoutCancel(r.Context()))
		tw := &tee{ResponseWriter: w}
		h.ServeHTTP(tw, r)
		ex := Exchange{Request: sent, RequestBody: body, Status: tw.status, Header: tw.header, Body: tw.body.Bytes()}
		if ex.Header == nil {
			// Nothing was written: net/http answers 200 with no body.
			ex.Status, ex.Header = http.StatusOK, w.Header().Clone()
		}
		if err := Check(ex); err != nil {
			t.Errorf("%s %s answered %d, which backend/api/openapi.yaml does not allow:\n%v", r.Method, r.URL.Path, ex.Status, err)
		}
	})
}

// tee passes an answer through and keeps a copy of it.
type tee struct {
	http.ResponseWriter
	mu     sync.Mutex
	status int
	header http.Header
	body   bytes.Buffer
}

func (w *tee) WriteHeader(status int) {
	w.mu.Lock()
	if w.header == nil {
		w.status, w.header = status, w.ResponseWriter.Header().Clone()
	}
	w.mu.Unlock()
	w.ResponseWriter.WriteHeader(status)
}

func (w *tee) Write(b []byte) (int, error) {
	w.mu.Lock()
	if w.header == nil {
		w.status, w.header = http.StatusOK, w.ResponseWriter.Header().Clone()
	}
	w.body.Write(b)
	w.mu.Unlock()
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the writer's Flush and deadlines.
func (w *tee) Unwrap() http.ResponseWriter { return w.ResponseWriter }
