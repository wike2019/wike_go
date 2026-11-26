package jwt

import (
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v4"
)

type Info struct {
	Name string
}

const (
	testSecret = "test-secret"
	testIssuer = "wike"
)

func TestCreateAndParse(t *testing.T) {
	token, err := Create[Info](Info{Name: "我是wike"}, 10*time.Second, testSecret, testIssuer)
	if err != nil {
		t.Fatalf("Create error: %v", err)
	}
	if token == "" {
		t.Fatal("empty token")
	}

	info, err := Parse[Info](token, testSecret)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if info.Name != "我是wike" {
		t.Fatalf("Parse got %+v", info)
	}

	var claims InfoData[Info]
	if _, err := gojwt.ParseWithClaims(token, &claims, func(*gojwt.Token) (interface{}, error) {
		return []byte(testSecret), nil
	}); err != nil {
		t.Fatalf("ParseWithClaims error: %v", err)
	}
	if claims.Issuer != testIssuer {
		t.Fatalf("issuer = %q", claims.Issuer)
	}
}

func TestParseWrongSecret(t *testing.T) {
	token, _ := Create[Info](Info{Name: "a"}, time.Minute, testSecret, testIssuer)
	if _, err := Parse[Info](token, "other"); err == nil {
		t.Fatal("expected signature error")
	}
}

func TestParseExpired(t *testing.T) {
	token, _ := Create[Info](Info{Name: "a"}, -time.Minute, testSecret, testIssuer)
	if _, err := Parse[Info](token, testSecret); err == nil {
		t.Fatal("expected expired error")
	}
}

func TestParseMalformed(t *testing.T) {
	if _, err := Parse[Info]("not.a.token", testSecret); err == nil {
		t.Fatal("expected malformed error")
	}
}

func TestCreateSignError(t *testing.T) {
	if _, err := Create[func()](func() {}, time.Minute, testSecret, testIssuer); err == nil {
		t.Fatal("expected sign error for unmarshalable claims")
	}
}
