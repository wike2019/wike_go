package utils

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestDecimal(t *testing.T) {
	tests := map[float64]float64{
		1.234:  1.23,
		1.235:  1.24,
		-2.5:   -2.5,
		0:      0,
		10.999: 11,
	}
	for in, want := range tests {
		if got := Decimal(in); got != want {
			t.Errorf("Decimal(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestDecimalArithmetic(t *testing.T) {
	a := decimal.NewFromFloat(1.5)
	b := decimal.NewFromFloat(0.5)

	if got := AddDecimal(a, b); !got.Equal(decimal.NewFromInt(2)) {
		t.Errorf("AddDecimal = %s", got)
	}
	if got := SubDecimal(a, b); !got.Equal(decimal.NewFromInt(1)) {
		t.Errorf("SubDecimal = %s", got)
	}
	if got := MulDecimal(a, b); !got.Equal(decimal.NewFromFloat(0.75)) {
		t.Errorf("MulDecimal = %s", got)
	}
	if got := DivDecimal(a, b); !got.Equal(decimal.NewFromInt(3)) {
		t.Errorf("DivDecimal = %s", got)
	}
}

func TestIntDecimal(t *testing.T) {
	if got := IntDecimal(decimal.NewFromFloat(3.99)); got != 3 {
		t.Errorf("IntDecimal = %d, want 3", got)
	}
	if got := IntDecimal(decimal.NewFromFloat(-3.99)); got != -3 {
		t.Errorf("IntDecimal = %d, want -3", got)
	}
}

func TestFloatDecimal(t *testing.T) {
	if got := FloatDecimal(1.25); !got.Equal(decimal.RequireFromString("1.25")) {
		t.Errorf("FloatDecimal = %s", got)
	}
}

func TestDecimalFloat(t *testing.T) {
	inexact := decimal.NewFromInt(1).Div(decimal.NewFromInt(3))
	if got := DecimalFloat(inexact); got < 0.333 || got > 0.334 {
		t.Errorf("DecimalFloat(1/3) = %v", got)
	}
	if got := DecimalFloat(decimal.NewFromFloat(1.5)); got != 1.5 {
		t.Errorf("DecimalFloat(1.5) = %v, want 1.5", got)
	}
	if got := DecimalFloat(decimal.Zero); got != 0 {
		t.Errorf("DecimalFloat(0) = %v, want 0", got)
	}
}
