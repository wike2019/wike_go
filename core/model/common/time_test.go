package common

import (
	"encoding/json"
	"testing"
	"time"
)

func TestLocalTimeIntMarshalJSON(t *testing.T) {
	ts := time.Date(2024, 1, 2, 3, 4, 5, 0, time.Local).Unix()
	b, err := json.Marshal(LocalTimeInt(ts))
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}
	if string(b) != `"2024-01-02 03:04:05"` {
		t.Fatalf("Marshal = %s", b)
	}

	zero := time.Time{}.Unix()
	b, _ = LocalTimeInt(zero).MarshalJSON()
	if string(b) != "null" {
		t.Fatalf("zero time Marshal = %s", b)
	}
}

func TestLocalTimeIntUnmarshalJSON(t *testing.T) {
	var v LocalTimeInt
	if err := json.Unmarshal([]byte("1700000000"), &v); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if int64(v) != 1700000000 {
		t.Fatalf("Unmarshal = %d", v)
	}
	if !v.ToTime().Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("ToTime = %v", v.ToTime())
	}
	if err := json.Unmarshal([]byte(`"abc"`), &v); err == nil {
		t.Fatal("expected error for non-number")
	}
}

func TestLocalTimeValueAndScan(t *testing.T) {
	var zero LocalTime
	v, err := zero.Value()
	if err != nil || v != nil {
		t.Fatalf("zero Value = %v, %v", v, err)
	}

	now := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	v, err = LocalTime(now).Value()
	if err != nil || !v.(time.Time).Equal(now) {
		t.Fatalf("Value = %v, %v", v, err)
	}

	var scanned LocalTime
	if err := scanned.Scan(now); err != nil {
		t.Fatalf("Scan error: %v", err)
	}
	if !time.Time(scanned).Equal(now) {
		t.Fatalf("Scan = %v", time.Time(scanned))
	}
	if err := scanned.Scan("not time"); err == nil {
		t.Fatal("expected scan error")
	}
}

func TestLocalTimeString(t *testing.T) {
	var nilTime *LocalTime
	if nilTime.String() != "" {
		t.Fatal("nil String should be empty")
	}
	zero := LocalTime{}
	if zero.String() != "" {
		t.Fatal("zero String should be empty")
	}
	lt := LocalTime(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC))
	if got := lt.String(); got != "2024-05-06 07:08:09" {
		t.Fatalf("String = %q", got)
	}
}

func TestLocalTimeJSON(t *testing.T) {
	var lt LocalTime
	if err := json.Unmarshal([]byte(`"2024-05-06 07:08:09"`), &lt); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	want := time.Date(2024, 5, 6, 7, 8, 9, 0, loc)
	if !time.Time(lt).Equal(want) {
		t.Fatalf("Unmarshal = %v, want %v", time.Time(lt), want)
	}

	b, err := json.Marshal(lt)
	if err != nil || string(b) != `"2024-05-06 07:08:09"` {
		t.Fatalf("Marshal = %s, %v", b, err)
	}

	b, _ = json.Marshal(LocalTime{})
	if string(b) != "null" {
		t.Fatalf("zero Marshal = %s", b)
	}

	var fromNull LocalTime
	if err := json.Unmarshal([]byte("null"), &fromNull); err != nil || !fromNull.IsZero() {
		t.Fatalf("null Unmarshal = %v, %v", time.Time(fromNull), err)
	}

	var bad LocalTime
	if err := bad.UnmarshalJSON([]byte(`"2024/05/06"`)); err == nil {
		t.Fatal("expected parse error")
	}
}
