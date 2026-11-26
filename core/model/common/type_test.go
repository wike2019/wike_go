package common

import (
	"encoding/json"
	"testing"
)

func TestArrJSON(t *testing.T) {
	a := Arr{1.0, "a", true}
	b, err := json.Marshal(a)
	if err != nil || string(b) != `[1,"a",true]` {
		t.Fatalf("Marshal = %s, %v", b, err)
	}

	var got Arr
	if err := json.Unmarshal([]byte(`[1,"a"]`), &got); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if len(got) != 2 || got[1] != "a" {
		t.Fatalf("Unmarshal = %v", got)
	}
	if err := got.UnmarshalJSON([]byte(`{}`)); err == nil {
		t.Fatal("expected unmarshal error")
	}
}

func TestArrValue(t *testing.T) {
	var nilArr Arr
	v, err := nilArr.Value()
	if err != nil || v != "[]" {
		t.Fatalf("nil Value = %v, %v", v, err)
	}
	v, err = Arr{"x"}.Value()
	if err != nil || string(v.([]byte)) != `["x"]` {
		t.Fatalf("Value = %v, %v", v, err)
	}
}

func TestArrScan(t *testing.T) {
	var a Arr
	if err := a.Scan(`[1,2]`); err != nil || len(a) != 2 {
		t.Fatalf("Scan string = %v, %v", a, err)
	}
	if err := a.Scan([]byte(`["x"]`)); err != nil || len(a) != 1 {
		t.Fatalf("Scan bytes = %v, %v", a, err)
	}
	if err := a.Scan(123); err == nil {
		t.Fatal("expected error for unsupported type")
	}
	if err := a.Scan(`not json`); err == nil {
		t.Fatal("expected error for invalid json")
	}
}

func TestJsonJSON(t *testing.T) {
	j := Json{"a": 1.0}
	b, err := json.Marshal(j)
	if err != nil || string(b) != `{"a":1}` {
		t.Fatalf("Marshal = %s, %v", b, err)
	}

	var got Json
	if err := json.Unmarshal([]byte(`{"k":"v"}`), &got); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if got["k"] != "v" {
		t.Fatalf("Unmarshal = %v", got)
	}
	if err := got.UnmarshalJSON([]byte(`[]`)); err == nil {
		t.Fatal("expected unmarshal error")
	}
}

func TestJsonValue(t *testing.T) {
	var nilJson Json
	v, err := nilJson.Value()
	if err != nil || v != "{}" {
		t.Fatalf("nil Value = %v, %v", v, err)
	}
	v, err = Json{"a": "b"}.Value()
	if err != nil || string(v.([]byte)) != `{"a":"b"}` {
		t.Fatalf("Value = %v, %v", v, err)
	}
}

func TestJsonScan(t *testing.T) {
	var j Json
	if err := j.Scan(`{"a":1}`); err != nil || j["a"] != 1.0 {
		t.Fatalf("Scan string = %v, %v", j, err)
	}
	if err := j.Scan([]byte(`{"b":2}`)); err != nil || j["b"] != 2.0 {
		t.Fatalf("Scan bytes = %v, %v", j, err)
	}
	if err := j.Scan(1); err == nil {
		t.Fatal("expected error for unsupported type")
	}
	if err := j.Scan(`[1]`); err == nil {
		t.Fatal("expected error for invalid json object")
	}
}
