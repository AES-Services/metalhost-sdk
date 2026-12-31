// Package restclient lets a generated Connect client call the REST API. The client stays as it is and gets an
// http.Client with a Transport: each call leaves as the REST request of its path, and the answer comes back as the
// client expects it.
//
// The SDK has a copy of this package, so it uses nothing else of this repository.
package restclient

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// Route is one path and the RPC that it stands for. The API's repository writes them (gen/rest).
type Route struct {
	RPC    string      `json:"rpc"` // "compute.ComputeService/GetVirtualMachine"
	Method string      `json:"method"`
	Path   string      `json:"path"`  // "/v1/projects/{project}/vms/{vm}"
	Short  string      `json:"short"` // "/v1/vms/{vm}", for a caller that does not know the project
	Bind   [][2]string `json:"bind"`  // a field of the request and the variable that it is in the path
	In     string      `json:"in"`    // the field whose own fields the body holds
	Mask   bool        `json:"mask"`  // the body holds what the update mask names
	Stream bool        `json:"stream"`
	Input  string      `json:"input"`
	Output string      `json:"output"`
}

// Table is all paths.
type Table struct {
	names  map[string]string
	routes map[string][]Route
	all    []Route
}

// ReadTable reads the JSON of gen/rest.
func ReadTable(raw []byte) (*Table, error) {
	var in struct {
		Names  map[string]string `json:"names"`
		Routes []Route           `json:"routes"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("read the REST paths: %w", err)
	}
	t := &Table{in.Names, map[string][]Route{}, in.Routes}
	for _, r := range in.Routes {
		t.routes[r.RPC] = append(t.routes[r.RPC], r)
	}
	return t, nil
}

// All are the paths, in the order of the API's reference.
func (t *Table) All() []Route { return t.all }

// Name is what a variable of the paths is in a resource's name, "virtual-machines/{}".
func (t *Table) Name(variable string) string { return t.names[variable] }

// Call is a request of the REST API. Body is nil for one without.
type Call struct {
	Route  Route
	Target string // the path and the query
	Body   []byte
}

// projectOrganization is the variable that holds the organization of the path's project. No path has it by this name.
const projectOrganization = "organization of the project"

// Call turns the request of an RPC, as JSON, into one of the REST API. Where an RPC has several paths it takes the
// one that says most about the request.
func (t *Table) Call(rpc string, request []byte) (*Call, error) {
	routes := t.routes[rpc]
	if len(routes) == 0 {
		return nil, fmt.Errorf("the API has no path for %s", rpc)
	}
	var best *Route
	var vars map[string]string
	var why error
	for _, r := range routes {
		var fields map[string]any
		if err := decode(request, &fields); err != nil {
			return nil, err
		}
		v, err := t.variables(&r, fields)
		if err != nil {
			why = err
		} else if best == nil || len(r.Bind) > len(best.Bind) {
			best, vars = &r, v
		}
	}
	if best == nil {
		return nil, why
	}
	var fields map[string]any
	if err := decode(request, &fields); err != nil {
		return nil, err
	}
	for _, b := range best.Bind {
		remove(fields, strings.Split(b[0], "."))
	}
	out := &Call{Route: *best, Target: fill(best, vars)}
	if best.In != "" {
		if err := spread(fields, best); err != nil {
			return nil, fmt.Errorf("%s: %w", rpc, err)
		}
	}
	if best.Method == http.MethodGet || best.Method == http.MethodDelete {
		q := url.Values{}
		query(q, "", fields)
		if len(q) > 0 {
			out.Target += "?" + q.Encode()
		}
		return out, nil
	}
	var err error
	out.Body, err = json.Marshal(fields)
	return out, err
}

func decode(raw []byte, into *map[string]any) error {
	*into = map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(into); err != nil {
		return fmt.Errorf("read the request: %w", err)
	}
	return nil
}

// variables are what the path's variables are for this request, or why it does not fit the path.
func (t *Table) variables(r *Route, fields map[string]any) (map[string]string, error) {
	vars := map[string]string{}
	for _, b := range r.Bind {
		value, _ := get(fields, strings.Split(b[0], ".")).(string)
		if value == "" {
			return nil, fmt.Errorf("%s is empty", b[0])
		}
		if !t.read(b[1], value, vars) {
			return nil, fmt.Errorf("%s: %q is no name of the form %s", b[0], value, cmp.Or(t.names[b[1]], b[1]+"s/{}"))
		}
	}
	for v := range t.names {
		if _, ok := vars[v]; !ok && strings.Contains(r.Path, "{"+v+"}") && (v != "project" || r.Short == "") {
			return nil, fmt.Errorf("the request does not say which %s", v)
		}
	}
	return vars, nil
}

// read takes the variables out of a resource's name.
func (t *Table) read(variable, value string, vars map[string]string) bool {
	form, parts := t.names[variable], strings.Split(value, "/")
	set := func(v, s string) bool {
		if old, ok := vars[v]; s == "" || ok && old != s {
			return false
		}
		vars[v] = s
		return true
	}
	// Some fields take an ID by itself.
	if len(parts) == 1 && !strings.Contains(form, "{project}") && !strings.Contains(form, "{organization}") {
		return set(variable, value)
	}
	for piece := range strings.SplitSeq(form, "/") {
		take := 1
		switch {
		case piece == "{project}" && len(parts) >= 4 && parts[0] == "organizations" && parts[2] == "projects":
			if !set(projectOrganization, parts[1]) || !set("project", parts[3]) {
				return false
			}
			take = 4
		case piece == "{project}":
			if len(parts) < 2 || parts[0] != "projects" || !set("project", parts[1]) {
				return false
			}
			take = 2
		case piece == "{organization}":
			if len(parts) < 2 || parts[0] != "organizations" || !set(projectOrganization, parts[1]) {
				return false
			}
			take = 2
		case len(parts) == 0:
			return false
		case piece == "{}":
			if !set(variable, parts[0]) {
				return false
			}
		case strings.HasPrefix(piece, "{"):
			if !set(strings.Trim(piece, "{}"), parts[0]) {
				return false
			}
		case piece != parts[0]:
			return false
		}
		parts = parts[take:]
	}
	return len(parts) == 0
}

func fill(r *Route, vars map[string]string) string {
	path := r.Path
	if vars["project"] == "" && r.Short != "" {
		path = r.Short
	}
	if o := vars[projectOrganization]; o != "" {
		path = strings.Replace(path, "/projects/{project}", "/organizations/"+url.PathEscape(o)+"/projects/{project}", 1)
	}
	segments := strings.Split(path, "/")
	for i, s := range segments {
		if strings.HasPrefix(s, "{") {
			segments[i] = url.PathEscape(vars[strings.Trim(s, "{}")])
		}
	}
	return strings.Join(segments, "/")
}

func get(fields map[string]any, path []string) any {
	v := fields[path[0]]
	if len(path) == 1 {
		return v
	}
	inner, _ := v.(map[string]any)
	return get(inner, path[1:])
}

func remove(fields map[string]any, path []string) {
	if len(path) == 1 {
		delete(fields, path[0])
	} else if inner, ok := fields[path[0]].(map[string]any); ok {
		remove(inner, path[1:])
	}
}

// spread puts the fields of the message in r.In beside the others. With an update mask it leaves those that the mask
// names: one that is empty in the message is null, which empties it.
func spread(fields map[string]any, r *Route) error {
	inner, _ := fields[r.In].(map[string]any)
	delete(fields, r.In)
	mask, masked := fields["updateMask"].(string)
	if r.Mask {
		delete(fields, "updateMask")
	}
	if r.Mask && masked && mask != "" {
		kept := map[string]any{}
		for path := range strings.SplitSeq(mask, ",") {
			name, _, _ := strings.Cut(path, ".")
			kept[name] = inner[name]
		}
		inner = kept
	}
	for k, v := range inner {
		if _, twice := fields[k]; twice {
			return fmt.Errorf("%s is in the request twice", k)
		}
		fields[k] = v
	}
	return nil
}

func query(q url.Values, prefix string, fields map[string]any) {
	for k, v := range fields {
		switch v := v.(type) {
		case nil:
		case map[string]any:
			query(q, prefix+k+".", v)
		case []any:
			for _, e := range v {
				q.Add(prefix+k, fmt.Sprint(e))
			}
		default:
			q.Set(prefix+k, fmt.Sprint(v))
		}
	}
}

// messageType asks for the messages that these clients are generated from. The API has another form for everybody else.
const messageType = "application/vnd.metalhost.message+json"

// Transport sends the calls of Connect clients as REST requests. Other requests pass as they are.
type Transport struct {
	Table *Table
	Base  http.RoundTripper // nil for http.DefaultTransport
}

// rpcOf splits "/metalhost.compute.v1.ComputeService/GetVirtualMachine" behind any prefix of the server's.
func rpcOf(path string) (prefix, rpc string) {
	i := strings.LastIndex(path, "/metalhost.")
	if i < 0 {
		return "", ""
	}
	area, rest, ok := strings.Cut(path[i+len("/metalhost."):], ".v1.")
	if !ok || strings.Count(rest, "/") != 1 {
		return "", ""
	}
	return path[:i], area + "." + rest
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	prefix, rpc := rpcOf(req.URL.Path)
	if rpc == "" || req.Method != http.MethodPost {
		return base.RoundTrip(req)
	}
	routes := t.Table.routes[rpc]
	if len(routes) == 0 {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("the API has no path for %s", rpc))
	}
	if routes[0].Stream {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("%s streams, which this client does not read", rpc))
	}
	raw, err := readBody(req)
	if err != nil {
		return nil, err
	}
	// A request that fits no path, for example with the name of something else, is not sent. Without a code of its own
	// it would look like an API that does not answer.
	binary := strings.HasPrefix(req.Header.Get("Content-Type"), "application/proto")
	if binary {
		if raw, err = toJSON(routes[0].Input, raw); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	call, err := t.Table.Call(rpc, raw)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	target, err := url.Parse(call.Target)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rpc, err)
	}
	out := req.Clone(req.Context())
	out.Method = call.Route.Method
	out.URL.Path, out.URL.RawPath, out.URL.RawQuery = prefix+target.Path, "", target.RawQuery
	if target.RawPath != "" {
		out.URL.RawPath = prefix + target.RawPath
	}
	for _, h := range []string{"Connect-Protocol-Version", "Connect-Timeout-Ms", "Content-Type", "Content-Encoding", "Content-Length", "Accept-Encoding"} {
		out.Header.Del(h)
	}
	out.Body, out.GetBody, out.ContentLength = http.NoBody, nil, 0
	if call.Body != nil {
		out.Header.Set("Content-Type", messageType)
		out.ContentLength = int64(len(call.Body))
		out.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(call.Body)), nil }
		out.Body, _ = out.GetBody()
	}
	if req.GetBody == nil && req.Body != nil && out.Method != http.MethodGet {
		// The caller wants no repeat behind its back. Go's transport repeats what has GetBody, and what has no body.
		out.GetBody = nil
		out.Body = io.NopCloser(bytes.NewReader(call.Body))
	}
	out.Header.Set("Accept", messageType)
	resp, err := base.RoundTrip(out)
	if err != nil || resp.StatusCode != http.StatusOK || !binary {
		return resp, err // an error is JSON for every client
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read the answer of %s: %w", rpc, err)
	}
	if answer, err = toBinary(call.Route.Output, answer); err != nil {
		return nil, err
	}
	resp.Header.Set("Content-Type", "application/proto")
	resp.Header.Del("Content-Length")
	resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(answer)), int64(len(answer))
	return resp, nil
}

func readBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	defer func() { _ = req.Body.Close() }()
	var from io.Reader = req.Body
	switch req.Header.Get("Content-Encoding") {
	case "", "identity":
	case "gzip":
		z, err := gzip.NewReader(req.Body)
		if err != nil {
			return nil, fmt.Errorf("read the request: %w", err)
		}
		from = z
	default:
		return nil, errors.New("the request has a compression that this client does not know")
	}
	return io.ReadAll(from)
}

func message(name string) (proto.Message, error) {
	kind, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(name))
	if err != nil {
		return nil, fmt.Errorf("find %s: %w", name, err)
	}
	return kind.New().Interface(), nil
}

func toJSON(name string, raw []byte) ([]byte, error) {
	m, err := message(name)
	if err != nil {
		return nil, err
	}
	if err := proto.Unmarshal(raw, m); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return protojson.Marshal(m)
}

func toBinary(name string, raw []byte) ([]byte, error) {
	m, err := message(name)
	if err != nil {
		return nil, err
	}
	// A newer server may answer with more than this client knows.
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, m); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return proto.Marshal(m)
}
