package fxTags

import (
	"testing"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

type greeter interface {
	Greet() string
}

type english struct{ prefix string }

func (e english) Greet() string { return e.prefix + "hello" }

func TestCreateTagAndGroup(t *testing.T) {
	if got := CreateTag("db"); got != ` name:"db" ` {
		t.Fatalf("CreateTag = %q", got)
	}
	if got := CreateGroup("routes"); got != ` group:"routes" ` {
		t.Fatalf("CreateGroup = %q", got)
	}
}

func TestParamList(t *testing.T) {
	got := ParamList("a", "b")
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("ParamList = %v", got)
	}
	if got := ParamList(); len(got) != 0 {
		t.Fatalf("ParamList() = %v", got)
	}
}

func TestCreate(t *testing.T) {
	var withoutParam, withParam string
	app := fxtest.New(t,
		fx.Provide(Create(func() string { return "base" }, CreateTag("base"), nil)),
		fx.Provide(Create(func(s string) string { return s + "-derived" }, CreateTag("derived"), ParamList(CreateTag("base")))),
		fx.Invoke(fx.Annotate(func(a, b string) {
			withoutParam, withParam = a, b
		}, fx.ParamTags(CreateTag("base"), CreateTag("derived")))),
	)
	app.RequireStart().RequireStop()

	if withoutParam != "base" || withParam != "base-derived" {
		t.Fatalf("got %q, %q", withoutParam, withParam)
	}
}

func TestCreateInterFace(t *testing.T) {
	var greetings []string
	app := fxtest.New(t,
		fx.Supply(fx.Annotate("mr ", fx.ResultTags(CreateTag("prefix")))),
		fx.Provide(CreateInterFace(func() english { return english{} }, new(greeter), CreateGroup("greeters"), nil)),
		fx.Provide(CreateInterFace(func(p string) english { return english{prefix: p} }, new(greeter), CreateGroup("greeters"), ParamList(CreateTag("prefix")))),
		fx.Invoke(fx.Annotate(func(list []greeter) {
			for _, g := range list {
				greetings = append(greetings, g.Greet())
			}
		}, fx.ParamTags(CreateGroup("greeters")))),
	)
	app.RequireStart().RequireStop()

	if len(greetings) != 2 {
		t.Fatalf("expected 2 greeters, got %v", greetings)
	}
	seen := map[string]bool{}
	for _, g := range greetings {
		seen[g] = true
	}
	if !seen["hello"] || !seen["mr hello"] {
		t.Fatalf("unexpected greetings: %v", greetings)
	}
}
