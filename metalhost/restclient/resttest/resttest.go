// Package resttest lets a test's server answer by RPC what a client asks by REST path. It is the other direction of
// package restclient, and takes every request at its word: use it in tests only.
package resttest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/AES-Services/metalhost-sdk/metalhost/restclient"
)

// Handler gives next, such as a Connect handler, each request as that of the RPC, with a JSON body. A path that the
// API does not have is a 404.
func Handler(table *restclient.Table, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rpc, request, err := rpcOf(table, r.Method, r.URL, body)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "unimplemented", "message": err.Error()})
			return
		}
		out := r.Clone(r.Context())
		area, rest, _ := strings.Cut(rpc, ".")
		out.Method, out.URL.Path, out.URL.RawPath, out.URL.RawQuery = http.MethodPost, "/metalhost."+area+".v1."+rest, "", ""
		out.RequestURI = out.URL.Path
		out.Header.Set("Content-Type", "application/json")
		out.Body, out.ContentLength = io.NopCloser(bytes.NewReader(request)), int64(len(request))
		next.ServeHTTP(w, out)
	})
}

func rpcOf(table *restclient.Table, method string, target *url.URL, body []byte) (string, []byte, error) {
	parts := strings.Split(strings.TrimPrefix(target.EscapedPath(), "/"), "/")
	for i, p := range parts {
		var err error
		if parts[i], err = url.PathUnescape(p); err != nil {
			return "", nil, err
		}
	}
	at, organization := 1, ""
	if len(parts) > 1 && parts[1] == "admin" {
		at = 2
	}
	if len(parts) >= at+4 && parts[at] == "organizations" && parts[at+2] == "projects" {
		organization = parts[at+1]
		parts = slices.Delete(parts, at, at+2)
	}
	var best *restclient.Route
	var form string
	for _, r := range table.All() {
		for _, path := range []string{r.Path, r.Short} {
			// "{" sorts behind every letter, so the smallest is the one with the earliest literal.
			if r.Method == method && path != "" && fits(path, parts) != nil && (best == nil || path < form) {
				best, form = &r, path
			}
		}
	}
	if best == nil {
		return "", nil, fmt.Errorf("the API has no %s %s", method, target.Path)
	}
	vars := fits(form, parts)
	kind, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(best.Input))
	if err != nil {
		return "", nil, err
	}
	b := builder{best, kind.Descriptor(), map[string]any{}}
	if len(body) > 0 {
		var fields map[string]any
		if err := json.Unmarshal(body, &fields); err != nil {
			return "", nil, err
		}
		b.body(fields)
	}
	for key, values := range target.Query() {
		b.query(key, values)
	}
	project := "projects/" + vars["project"]
	if organization != "" {
		project = "organizations/" + organization + "/" + project
	}
	for _, bind := range best.Bind {
		name := strings.NewReplacer("{project}", project, "{organization}", "organizations/"+organization, "{}", vars[bind[1]], "{vpc}", vars["vpc"],
			"{billing_account}", vars["billing_account"], "{user}", vars["user"]).Replace(table.Name(bind[1]))
		put(b.fields, strings.Split(bind[0], "."), name)
	}
	raw, err := json.Marshal(b.fields)
	if err != nil {
		return "", nil, err
	}
	m := kind.New().Interface()
	if err := protojson.Unmarshal(raw, m); err != nil {
		return "", nil, fmt.Errorf("%s: %w", best.RPC, err)
	}
	raw, err = protojson.Marshal(m)
	return best.RPC, raw, err
}

func fits(path string, parts []string) map[string]string {
	pieces := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(pieces) != len(parts) {
		return nil
	}
	vars := map[string]string{}
	for i, p := range pieces {
		if strings.HasPrefix(p, "{") {
			vars[strings.Trim(p, "{}")] = parts[i]
		} else if p != parts[i] {
			return nil
		}
	}
	return vars
}

type builder struct {
	route  *restclient.Route
	input  protoreflect.MessageDescriptor
	fields map[string]any
}

// place is where a field of the body or the query belongs, and what it is.
func (b builder) place(key string) (map[string]any, protoreflect.FieldDescriptor) {
	f := b.input.Fields().ByJSONName(key)
	inPath := slices.ContainsFunc(b.route.Bind, func(bind [2]string) bool { return bind[0] == key })
	if b.route.In == "" || f != nil && key != b.route.In && !inPath {
		return b.fields, f
	}
	inner, _ := b.fields[b.route.In].(map[string]any)
	if inner == nil {
		inner = map[string]any{}
		b.fields[b.route.In] = inner
	}
	return inner, b.input.Fields().ByJSONName(b.route.In).Message().Fields().ByJSONName(key)
}

func (b builder) body(fields map[string]any) {
	var mask []string
	for key, value := range fields {
		into, f := b.place(key)
		into[key] = value
		if f != nil && f.Parent() != b.input {
			mask = append(mask, key)
		}
	}
	if b.route.Mask {
		slices.Sort(mask)
		b.fields["updateMask"] = strings.Join(mask, ",")
	}
}

func (b builder) query(key string, values []string) {
	first, rest, _ := strings.Cut(key, ".")
	into, f := b.place(first)
	name := first
	for rest != "" && f != nil {
		next, _ := into[name].(map[string]any)
		if next == nil {
			next = map[string]any{}
			into[name] = next
		}
		into = next
		if f.IsMap() {
			name, f = rest, nil
			break
		}
		name, rest, _ = strings.Cut(rest, ".")
		f = f.Message().Fields().ByJSONName(name)
	}
	switch {
	case f != nil && f.IsList():
		into[name] = values
	case f != nil && f.Kind() == protoreflect.BoolKind:
		into[name] = values[0] == "true"
	default:
		into[name] = values[0]
	}
}

func put(fields map[string]any, path []string, value string) {
	for _, p := range path[:len(path)-1] {
		next, _ := fields[p].(map[string]any)
		if next == nil {
			next = map[string]any{}
			fields[p] = next
		}
		fields = next
	}
	fields[path[len(path)-1]] = value
}
