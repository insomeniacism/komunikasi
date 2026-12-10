package httpadapter

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadParamsJSONFlatten(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/v1/statuses?x=1", strings.NewReader(`{"status":"hi","media_ids":["a","b"],"poll":{"options":["y","n"],"expires_in":600,"multiple":true},"sensitive":false}`))
	r.Header.Set("Content-Type", "application/json")
	p, err := readParams(httptest.NewRecorder(), r)
	if err != nil {
		t.Fatal(err)
	}
	if p.Get("status") != "hi" || len(p.All("media_ids")) != 2 || len(p.All("poll[options]")) != 2 ||
		p.Int("poll[expires_in]", 0) != 600 || !p.Bool("poll[multiple]") || p.Bool("sensitive") || p.Get("x") != "1" {
		t.Fatalf("unexpected params: %+v", p.values)
	}
}

func TestReadParamsForm(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader("status=hi&media_ids[]=a&media_ids[]=b&poll[options][]=x"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	p, err := readParams(httptest.NewRecorder(), r)
	if err != nil || p.Get("status") != "hi" || len(p.All("media_ids")) != 2 || len(p.All("poll[options]")) != 1 {
		t.Fatalf("unexpected params: %+v %v", p, err)
	}
}

func TestIDTime(t *testing.T) {
	if _, ok := idTime("abc"); ok {
		t.Error("non-numeric id")
	}
	tm, ok := idTime("117761290245691583")
	if !ok || tm.Year() < 2024 {
		t.Errorf("idTime = %v %v", tm, ok)
	}
}
