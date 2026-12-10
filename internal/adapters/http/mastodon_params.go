package httpadapter

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// params reads Mastodon-style request parameters from the query string, a JSON
// body or a (multipart) form. JSON objects are flattened to form keys, so
// {"poll":{"options":["a"]}} reads like poll[options][]=a.
type params struct {
	values map[string][]string
}

const maxParamBody = 1 << 20

func readParams(w http.ResponseWriter, r *http.Request) (*params, error) {
	p := &params{values: map[string][]string{}}
	for k, v := range r.URL.Query() {
		p.values[k] = append(p.values[k], v...)
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Body == nil {
		return p, nil
	}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch ct {
	case "application/json":
		var body map[string]any
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxParamBody))
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil {
			return nil, fmt.Errorf("invalid JSON body")
		}
		flatten("", body, p.values)
	case "multipart/form-data":
		// File parts are read separately by the media handlers.
		return p, nil
	default:
		r.Body = http.MaxBytesReader(w, r.Body, maxParamBody)
		if err := r.ParseForm(); err != nil {
			return nil, fmt.Errorf("invalid form body")
		}
		for k, v := range r.PostForm {
			p.values[k] = append(p.values[k], v...)
		}
	}
	return p, nil
}

func flatten(prefix string, v any, out map[string][]string) {
	key := func(k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "[" + k + "]"
	}
	switch t := v.(type) {
	case map[string]any:
		for k, sub := range t {
			flatten(key(k), sub, out)
		}
	case []any:
		for _, item := range t {
			if m, ok := item.(map[string]any); ok {
				flatten(prefix+"[]", m, out)
				continue
			}
			out[prefix+"[]"] = append(out[prefix+"[]"], scalar(item))
		}
	case nil:
	default:
		out[prefix] = append(out[prefix], scalar(t))
	}
}

func scalar(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case json.Number:
		return t.String()
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func (p *params) withForm(r *http.Request) {
	if r.MultipartForm != nil {
		for k, v := range r.MultipartForm.Value {
			p.values[k] = append(p.values[k], v...)
		}
	}
}

func (p *params) Has(k string) bool { _, ok := p.values[k]; return ok }

func (p *params) Get(k string) string {
	if v := p.values[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// All returns values of k[] (and k).
func (p *params) All(k string) []string {
	out := append([]string{}, p.values[k+"[]"]...)
	return append(out, p.values[k]...)
}

func (p *params) Bool(k string) bool {
	switch strings.ToLower(p.Get(k)) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

func (p *params) Int(k string, def int) int {
	if n, err := strconv.Atoi(p.Get(k)); err == nil {
		return n
	}
	return def
}
