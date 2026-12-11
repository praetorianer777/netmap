// Package api serves netmap's HTTP API under Prefix: the graph, its
// locations, the changes made to it and its drift, the elements that no
// longer fit their types, the types it accepts, the
// importers, imports that wait in a preview until a person confirms or
// discards them, discovery runs that stage such imports, and where the map
// places each node. The embedded OpenAPI
// document, served at Prefix+"/openapi.json", describes every route.
//
// Without RequireSignIn the API has no authentication; whoever reaches the
// listen address can read and change the graph.
package api

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/types"
)

// Prefix is the path every route of the API starts with.
const Prefix = "/api/v1"

// MaxBodyBytes is the largest request body the API reads. A larger body is
// refused with 413.
const MaxBodyBytes = 8 << 20

//go:embed openapi.json
var openAPI []byte

// OpenAPI returns the OpenAPI 3.1 document that describes the API.
func OpenAPI() []byte { return append([]byte(nil), openAPI...) }

type route struct {
	method string
	// path is relative to Prefix and uses the wildcard syntax of
	// net/http.ServeMux, which matches OpenAPI's path templates.
	path   string
	handle func(*Server, http.ResponseWriter, *http.Request)
}

// routes is kept as data so that TestOpenAPICoversRoutes can compare it
// with the OpenAPI document.
var routes = []route{
	{http.MethodGet, "/openapi.json", (*Server).getOpenAPI},
	{http.MethodPost, "/session", (*Server).postSession},
	{http.MethodGet, "/session", (*Server).getSession},
	{http.MethodDelete, "/session", (*Server).deleteSession},
	{http.MethodGet, "/types", (*Server).getTypes},
	{http.MethodGet, "/importers", (*Server).getImporters},
	{http.MethodGet, "/graph", (*Server).getGraph},
	{http.MethodGet, "/nodes/{id}", (*Server).getNode},
	{http.MethodDelete, "/nodes/{id}", (*Server).deleteNode},
	{http.MethodDelete, "/nodes/{id}/rides-over/{lower}", (*Server).deleteNodeRidesOver},
	{http.MethodDelete, "/nodes/{id}/attrs/{state}/{name}", (*Server).deleteNodeAttr},
	{http.MethodGet, "/links/{id}", (*Server).getLink},
	{http.MethodDelete, "/links/{id}", (*Server).deleteLink},
	{http.MethodDelete, "/links/{id}/rides-over/{lower}", (*Server).deleteLinkRidesOver},
	{http.MethodDelete, "/links/{id}/attrs/{state}/{name}", (*Server).deleteLinkAttr},
	{http.MethodGet, "/locations", (*Server).getLocations},
	{http.MethodPost, "/locations", (*Server).postLocation},
	{http.MethodPut, "/nodes/{id}/location", (*Server).putNodeLocation},
	{http.MethodPut, "/nodes/{id}/type", (*Server).putNodeType},
	{http.MethodPut, "/links/{id}/type", (*Server).putLinkType},
	{http.MethodGet, "/misfits", (*Server).getMisfits},
	{http.MethodGet, "/changes", (*Server).getChanges},
	{http.MethodGet, "/drift", (*Server).getDrift},
	{http.MethodPost, "/imports", (*Server).postImport},
	{http.MethodGet, "/imports/{id}", (*Server).getImport},
	{http.MethodPost, "/imports/{id}/confirm", (*Server).confirmImport},
	{http.MethodDelete, "/imports/{id}", (*Server).discardImport},
	{http.MethodPost, "/discoveries", (*Server).postDiscovery},
	{http.MethodGet, "/discoveries/{id}", (*Server).getDiscovery},
	{http.MethodDelete, "/discoveries/{id}", (*Server).cancelDiscovery},
	{http.MethodGet, "/positions", (*Server).getPositions},
	{http.MethodPut, "/positions", (*Server).putPositions},
	{http.MethodDelete, "/positions", (*Server).deletePositions},
	{http.MethodGet, "/auto-apply", (*Server).getAutoApply},
	{http.MethodPut, "/auto-apply", (*Server).putAutoApply},
}

// Server is the API's http.Handler. It serves one graph, either an empty
// one held in memory (New) or one that is saved elsewhere (NewForGraph).
// The map's node positions start empty and are held in memory unless
// KeepPositions names where to save them. It is safe for concurrent use.
type Server struct {
	// mu guards g: the graph is not safe for concurrent use, so readers
	// hold mu for reading and confirming an import holds it for writing.
	mu        sync.RWMutex
	g         *graph.Graph
	live      *types.Live
	importers *importer.Registry
	pending   *merge.Pending
	// save makes the changes of a confirmed import, a new location or a
	// placement durable; nil when the graph is held in memory only.
	save func() error

	// formats maps a pending import's ID to the importer that read it,
	// which merge.Staged does not record.
	formatsMu sync.Mutex
	formats   map[string]string

	positions positions

	autoApply autoApply

	discoveries discoveries

	// auth is nil unless RequireSignIn was called.
	auth *auth.Auth
	// localHosts is set by OnlyLocalHosts.
	localHosts bool

	mux     *http.ServeMux
	handler http.Handler
}

// New returns a Server over an empty graph whose types live holds, reading
// imports with the importers of importers.
func New(live *types.Live, importers *importer.Registry) *Server {
	return NewForGraph(graph.New(live), live, importers, nil)
}

// NewForGraph returns a Server over g, which must accept the types live
// holds and must not be used elsewhere while the Server serves. After each
// confirmed import, created location, placed node, changed type and
// removal it calls save, unless save is nil, and answers 500 when save
// fails: the change is then applied but not saved.
func NewForGraph(g *graph.Graph, live *types.Live, importers *importer.Registry, save func() error) *Server {
	s := &Server{
		g:         g,
		live:      live,
		importers: importers,
		save:      save,
		pending:   merge.NewLivePending(g, live),
		formats:   map[string]string{},
		mux:       http.NewServeMux(),
	}
	for _, rt := range routes {
		h := rt.handle
		s.mux.HandleFunc(rt.method+" "+Prefix+rt.path, func(w http.ResponseWriter, r *http.Request) {
			if limitBody(w, r) {
				h(s, w, r)
			}
		})
	}
	s.mux.HandleFunc("/", s.notRouted)
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "refused a change sent from another web origin")
	}))
	s.handler = cop.Handler(http.HandlerFunc(s.serve))
	return s
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if s.localHosts && !safeMethod(r.Method) && !isLocalHost(r.Host) {
		writeError(w, http.StatusForbidden, "refused a change addressed to host "+strconv.Quote(r.Host)+": netmap listens on the local machine only")
		return
	}
	if s.auth != nil {
		s.guard(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// OnlyLocalHosts makes requests that change data answer 403 unless their
// Host header names the local machine: localhost or a loopback address.
// A web page that rebinds its own DNS name to 127.0.0.1 then cannot change
// the graph of a netmap that listens on the local machine only. Call it
// before the Server serves.
func (s *Server) OnlyLocalHosts() { s.localHosts = true }

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func isLocalHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && ip.Unmap().IsLoopback()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// limitBody answers 413 and returns false when r's body is larger than
// MaxBodyBytes. It runs after the sign-in guard and before any handler
// reads the body. A body of unknown length is read here in full: a
// handler that stops at the end of the first JSON value would otherwise
// accept any amount of trailing data.
func limitBody(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength > MaxBodyBytes {
		writeTooLarge(w)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	if r.ContentLength >= 0 {
		return true
	}
	b, err := io.ReadAll(r.Body)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeTooLarge(w)
		return false
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body: "+err.Error())
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	r.ContentLength = int64(len(b))
	return true
}

func writeTooLarge(w http.ResponseWriter) {
	writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body larger than %d bytes", MaxBodyBytes))
}

// notRouted answers in JSON what ServeMux would answer in text: 405 with
// an Allow header when the path is routed for other methods, else 404.
func (s *Server) notRouted(w http.ResponseWriter, r *http.Request) {
	var allow []string
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		probe := r.Clone(r.Context())
		probe.Method = m
		if _, pattern := s.mux.Handler(probe); pattern != "/" {
			allow = append(allow, m)
		}
	}
	if len(allow) == 0 {
		writeError(w, http.StatusNotFound, "no such route: "+r.URL.Path)
		return
	}
	for _, m := range allow {
		w.Header().Add("Allow", m)
	}
	writeError(w, http.StatusMethodNotAllowed, fmt.Sprintf("method %s not allowed on %s", r.Method, r.URL.Path))
}

func (s *Server) getOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write(openAPI)
}

type typesJSON struct {
	Layers    []graph.Layer `json:"layers"`
	NodeTypes []typeJSON    `json:"nodeTypes"`
	LinkTypes []typeJSON    `json:"linkTypes"`
}

type typeJSON struct {
	Name       string          `json:"name"`
	Kind       types.Kind      `json:"kind"`
	Layer      graph.Layer     `json:"layer"`
	Identity   [][]string      `json:"identity"`
	Attributes []attributeJSON `json:"attributes"`
}

type attributeJSON struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Type        types.ValueType `json:"type"`
	Required    bool            `json:"required"`
}

func (s *Server) getTypes(w http.ResponseWriter, _ *http.Request) {
	reg := s.live.Registry()
	writeJSON(w, http.StatusOK, typesJSON{
		Layers:    graph.Layers(),
		NodeTypes: typesOf(reg.NodeTypes()),
		LinkTypes: typesOf(reg.LinkTypes()),
	})
}

func typesOf(ts []types.Type) []typeJSON {
	out := make([]typeJSON, 0, len(ts))
	for _, t := range ts {
		attrs := make([]attributeJSON, 0, len(t.Attributes))
		for _, a := range t.Attributes {
			attrs = append(attrs, attributeJSON{a.Name, a.Description, a.Type, a.Required})
		}
		identity := make([][]string, 0, len(t.Identity))
		for _, key := range t.Identity {
			identity = append(identity, append([]string{}, key...))
		}
		out = append(out, typeJSON{t.Name, t.Kind, t.Layer, identity, attrs})
	}
	return out
}

type importersJSON struct {
	Importers []importerJSON `json:"importers"`
}

type importerJSON struct {
	Name string `json:"name"`
}

func (s *Server) getImporters(w http.ResponseWriter, _ *http.Request) {
	out := importersJSON{Importers: []importerJSON{}}
	for _, imp := range s.importers.List() {
		out.Importers = append(out.Importers, importerJSON{imp.Name()})
	}
	writeJSON(w, http.StatusOK, out)
}

type graphJSON struct {
	Nodes []nodeJSON `json:"nodes"`
	Links []linkJSON `json:"links"`
}

type nodeJSON struct {
	ID     graph.ID    `json:"id"`
	Type   string      `json:"type"`
	Layer  graph.Layer `json:"layer"`
	Source string      `json:"source"`
	Attrs  []attrJSON  `json:"attrs"`
	// RidesOver lists the elements this one rides over, and
	// RidesOverSources who recorded each of those relations.
	RidesOver        []graph.ID          `json:"ridesOver"`
	RidesOverSources map[graph.ID]string `json:"ridesOverSources"`
	// Location is the location the node is placed in, empty when it is
	// placed nowhere, and LocationSource who placed it there. Links are
	// never placed.
	Location       graph.ID `json:"location,omitempty"`
	LocationSource string   `json:"locationSource,omitempty"`
}

type linkJSON struct {
	nodeJSON
	A graph.ID `json:"a"`
	B graph.ID `json:"b"`
}

type attrJSON struct {
	Name   string      `json:"name"`
	State  graph.State `json:"state"`
	Value  string      `json:"value"`
	Source string      `json:"source"`
	At     time.Time   `json:"at"`
	// Malformed is why an observed value does not match its value type.
	Malformed string `json:"malformed,omitempty"`
}

func (s *Server) getGraph(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	out := graphJSON{Nodes: []nodeJSON{}, Links: []linkJSON{}}
	for _, n := range s.g.Nodes() {
		out.Nodes = append(out.Nodes, s.node(n))
	}
	for _, l := range s.g.Links() {
		out.Links = append(out.Links, s.link(l))
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getNode(w http.ResponseWriter, r *http.Request) {
	id := graph.ID(r.PathValue("id"))
	s.mu.RLock()
	n, ok := s.g.Node(id)
	var out nodeJSON
	if ok {
		out = s.node(n)
	}
	s.mu.RUnlock()
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no node %q", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getLink(w http.ResponseWriter, r *http.Request) {
	id := graph.ID(r.PathValue("id"))
	s.mu.RLock()
	l, ok := s.g.Link(id)
	var out linkJSON
	if ok {
		out = s.link(l)
	}
	s.mu.RUnlock()
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no link %q", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// node and link must be called with mu held.
func (s *Server) node(n graph.Node) nodeJSON {
	out := nodeJSON{ID: n.ID, Type: n.Type, Layer: n.Layer, Source: n.Source, Attrs: []attrJSON{},
		RidesOver: []graph.ID{}, RidesOverSources: map[graph.ID]string{}}
	for _, a := range s.g.Attrs(n.ID) {
		out.Attrs = append(out.Attrs, attrJSON{a.Name, a.State, a.Value.Value, a.Source, a.At, s.g.Malformed(n.ID, a.State, a.Name)})
	}
	for _, lower := range s.g.RidesOver(n.ID) {
		out.RidesOver = append(out.RidesOver, lower)
		out.RidesOverSources[lower], _ = s.g.RidesOverSource(n.ID, lower)
	}
	if loc, ok := s.g.LocationOf(n.ID); ok {
		out.Location = loc.ID
		out.LocationSource, _ = s.g.PlacementSource(n.ID)
	}
	return out
}

func (s *Server) link(l graph.Link) linkJSON {
	return linkJSON{nodeJSON: s.node(graph.Node{ID: l.ID, Type: l.Type, Layer: l.Layer, Source: l.Source}), A: l.A, B: l.B}
}

type locationsJSON struct {
	Locations []locationJSON `json:"locations"`
}

type locationJSON struct {
	ID     graph.ID    `json:"id"`
	Name   string      `json:"name,omitempty"`
	Level  graph.Level `json:"level"`
	Parent graph.ID    `json:"parent,omitempty"`
	Source string      `json:"source"`
}

func locationOf(l graph.Location) locationJSON {
	return locationJSON{l.ID, l.Name, l.Level, l.Parent, l.Source}
}

func (s *Server) getLocations(w http.ResponseWriter, _ *http.Request) {
	out := locationsJSON{Locations: []locationJSON{}}
	s.mu.RLock()
	for _, l := range s.g.Locations() {
		out.Locations = append(out.Locations, locationOf(l))
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}

type importJSON struct {
	ID       string        `json:"id"`
	Importer string        `json:"importer"`
	Source   string        `json:"source"`
	Preview  merge.Preview `json:"preview"`
	Notes    []string      `json:"notes,omitempty"`
	// Applied is true when the import's source is marked for automatic
	// application and the import was applied without waiting for
	// confirmation; ID then names no pending import.
	Applied bool `json:"applied"`
}

type ambiguousJSON struct {
	Error      string   `json:"error"`
	Code       string   `json:"code"`
	Candidates []string `json:"candidates"`
}

func (s *Server) postImport(w http.ResponseWriter, r *http.Request) {
	in, err := readImportRequest(r.Header.Get("Content-Type"), http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeTooLarge(w)
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	format, source := r.URL.Query().Get("format"), r.URL.Query().Get("source")
	if in.format != "" {
		format = in.format
	}
	if in.source != "" {
		source = in.source
	}
	host := strings.TrimSpace(r.URL.Query().Get("host"))
	if h := strings.TrimSpace(in.host); h != "" {
		host = h
	}
	network := strings.TrimSpace(r.URL.Query().Get("network"))
	if n := strings.TrimSpace(in.network); n != "" {
		network = n
	}
	imp, ok := s.pickImporter(w, format, in.input)
	if !ok {
		return
	}
	if source == "" {
		file := strings.TrimSpace(r.URL.Query().Get("name"))
		if f := cmp.Or(strings.TrimSpace(in.name), strings.TrimSpace(in.fileName)); f != "" {
			file = f
		}
		source = importer.Source(imp, in.input, importer.Origin{Host: host, Network: network, File: file})
	}
	frag, err := importer.ImportFor(imp, in.input, source, host)
	if code, ok := hostErrorCode(err); ok {
		writeJSON(w, http.StatusUnprocessableEntity, errorJSON{Error: err.Error(), Code: code})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	frag.SetNetwork(network)
	staged, applied, err := s.stageOrApply(frag, source)
	if isApplyError(err) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if applied {
		writeJSON(w, http.StatusOK, importJSON{staged.ID, imp.Name(), staged.Source, staged.Preview, staged.Notes, true})
		return
	}
	s.formatsMu.Lock()
	s.formats[staged.ID] = imp.Name()
	s.formatsMu.Unlock()
	w.Header().Set("Location", Prefix+"/imports/"+staged.ID)
	writeJSON(w, http.StatusCreated, importJSON{staged.ID, imp.Name(), staged.Source, staged.Preview, staged.Notes, false})
}

// Error codes of a 422 from POST /imports about the host an input
// describes, so that a client such as the web interface can ask the user
// for the host's name and post the input again.
const (
	codeHostNeeded   = "host_needed"
	codeHostMismatch = "host_mismatch"
	codeHostNotTaken = "host_not_taken"
)

// codeImporterNeeded is the error code of a 409 from POST /imports for an
// input that several importers recognise equally well, so that a client
// can ask the user to choose one of the candidates and post the input again
// with it as format.
const codeImporterNeeded = "importer_needed"

// codePreviewOutdated marks a 409 from confirming an import whose preview
// no longer matches what it would change, so that a client can tell the
// user to review a fresh preview.
const codePreviewOutdated = "preview_outdated"

func hostErrorCode(err error) (string, bool) {
	switch {
	case errors.Is(err, importer.ErrHostNeeded):
		return codeHostNeeded, true
	case errors.Is(err, importer.ErrHostMismatch):
		return codeHostMismatch, true
	case errors.Is(err, importer.ErrHostNotTaken):
		return codeHostNotTaken, true
	}
	return "", false
}

// importRequest is what a POST to /imports carries besides its query.
type importRequest struct {
	input []byte
	// format, source, host, network and name are the form fields of that
	// name, empty when the body is no form or the form leaves them out.
	format, source, host, network, name string
	// fileName is the name of the uploaded file, empty unless the input
	// came as a multipart file part.
	fileName string
}

// readImportRequest reads body by its media type: a multipart or URL-encoded
// form carries the input in exactly one of the fields file and text, any
// other media type is the input itself. A form whose input is empty or
// blank is an error.
func readImportRequest(contentType string, body io.Reader) (importRequest, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = ""
	}
	var in importRequest
	switch mediaType {
	case "multipart/form-data":
		in, err = readMultipart(body, params["boundary"])
	case "application/x-www-form-urlencoded":
		in, err = readURLEncoded(body)
	default:
		in.input, err = io.ReadAll(body)
		if err != nil {
			err = fmt.Errorf("read request body: %w", err)
		}
		return in, err
	}
	if err != nil {
		return in, err
	}
	if len(bytes.TrimSpace(in.input)) == 0 {
		return in, errors.New("the input in the form is empty")
	}
	return in, nil
}

var errFileAndText = errors.New("the form must carry the input in exactly one of the fields file and text")

func readURLEncoded(body io.Reader) (importRequest, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return importRequest{}, fmt.Errorf("read request body: %w", err)
	}
	form, err := url.ParseQuery(string(b))
	if err != nil {
		return importRequest{}, fmt.Errorf("parse form: %w", err)
	}
	if form.Has("file") || !form.Has("text") {
		return importRequest{}, errFileAndText
	}
	return importRequest{input: []byte(form.Get("text")), format: form.Get("format"), source: form.Get("source"), host: form.Get("host"), network: form.Get("network"), name: form.Get("name")}, nil
}

// readMultipart streams the parts of body one after the other, so that no
// part is spooled to disk; the caller bounds the whole body.
func readMultipart(body io.Reader, boundary string) (importRequest, error) {
	if boundary == "" {
		return importRequest{}, errors.New("multipart form without boundary")
	}
	var in importRequest
	var seenInput bool
	mr := multipart.NewReader(body, boundary)
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return importRequest{}, fmt.Errorf("read multipart form: %w", err)
		}
		name := p.FormName()
		switch name {
		case "file", "text", "format", "source", "host", "network", "name":
		default:
			continue
		}
		v, err := io.ReadAll(p)
		if err != nil {
			return importRequest{}, fmt.Errorf("read form field %s: %w", name, err)
		}
		switch name {
		case "file", "text":
			if seenInput {
				return importRequest{}, errFileAndText
			}
			seenInput = true
			in.input = v
			if name == "file" {
				in.fileName = p.FileName()
			}
		case "format":
			in.format = string(v)
		case "source":
			in.source = string(v)
		case "host":
			in.host = string(v)
		case "network":
			in.network = string(v)
		case "name":
			in.name = string(v)
		}
	}
	if !seenInput {
		return importRequest{}, errFileAndText
	}
	return in, nil
}

// pickImporter returns the importer format names, or the one that detects
// input best when format is empty. It writes the error response itself
// and returns false when there is none.
func (s *Server) pickImporter(w http.ResponseWriter, format string, input []byte) (importer.Importer, bool) {
	if format != "" {
		imp, ok := s.importers.Get(format)
		if !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown format %q", format))
		}
		return imp, ok
	}
	m, err := s.importers.Detect(input)
	if amb, ok := errors.AsType[*importer.AmbiguousError](err); ok {
		writeJSON(w, http.StatusConflict, ambiguousJSON{Error: err.Error() + "; name one with the parameter format", Code: codeImporterNeeded, Candidates: amb.Candidates})
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return m.Importer, true
}

func (s *Server) getImport(w http.ResponseWriter, r *http.Request) {
	staged, err := s.pending.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	s.formatsMu.Lock()
	format := s.formats[staged.ID]
	s.formatsMu.Unlock()
	writeJSON(w, http.StatusOK, importJSON{staged.ID, format, staged.Source, staged.Preview, staged.Notes, false})
}

func (s *Server) confirmImport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	err := s.pending.Confirm(id)
	s.mu.Unlock()
	if s.save != nil {
		if serr := s.save(); serr != nil && err == nil {
			err = fmt.Errorf("confirm import %q: applied but not saved: %w", id, serr)
		}
	}
	if !errors.Is(err, merge.ErrUnknownImport) {
		s.forget(id)
	}
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, merge.ErrUnknownImport):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, merge.ErrPreviewOutdated):
		writeJSON(w, http.StatusConflict, errorJSON{Error: err.Error() + "; post the input again for a fresh preview", Code: codePreviewOutdated})
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) discardImport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.pending.Discard(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	s.forget(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) forget(id string) {
	s.formatsMu.Lock()
	delete(s.formats, id)
	s.formatsMu.Unlock()
}

type errorJSON struct {
	Error string `json:"error"`
	// Code names the error for a program to act on; empty for most errors.
	Code string `json:"code,omitempty"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorJSON{Error: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
