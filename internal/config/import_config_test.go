package config

import (
	"strings"
	"testing"
)

func loadCfg(t *testing.T, body string) *Config {
	t.Helper()
	cfg, err := LoadFromBytes([]byte(body))
	if err != nil {
		t.Fatalf("LoadFromBytes failed (the import block must never break Load): %v", err)
	}
	return cfg
}

const importBase = `project:
  name: p
  repo: r
adapters:
  create:
    manual-create:
      mode: sync
defaults:
  create: manual-create
`

func TestResolveImportIDProperty_Valid(t *testing.T) {
	cfg := loadCfg(t, importBase+`import:
  id-property:
    fx: gtms
    fy: tags
`)
	prop, ok, err := cfg.ResolveImportIDProperty("fx")
	if err != nil || !ok || prop != "gtms" {
		t.Fatalf("fx: prop=%q ok=%v err=%v", prop, ok, err)
	}
	prop, ok, err = cfg.ResolveImportIDProperty("fy")
	if err != nil || !ok || prop != "tags" {
		t.Fatalf("fy: prop=%q ok=%v err=%v", prop, ok, err)
	}
	// A framework with no entry -> no property, no error.
	_, ok, err = cfg.ResolveImportIDProperty("fz")
	if err != nil || ok {
		t.Fatalf("fz should have no entry: ok=%v err=%v", ok, err)
	}
}

func TestResolveImportIDProperty_Absent(t *testing.T) {
	cfg := loadCfg(t, importBase)
	_, ok, err := cfg.ResolveImportIDProperty("fx")
	if err != nil || ok {
		t.Fatalf("absent import block: ok=%v err=%v", ok, err)
	}
}

func TestResolveImportIDProperty_WrongShapes(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"id-property is a list", importBase + "import:\n  id-property:\n    - fx\n    - gtms\n"},
		{"value is a list", importBase + "import:\n  id-property:\n    fx:\n      - a\n      - b\n"},
		{"value is a number", importBase + "import:\n  id-property:\n    fx: 123\n"},
		{"empty property name", importBase + "import:\n  id-property:\n    fx: \"\"\n"},
		{"import is a scalar", importBase + "import: nonsense\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := loadCfg(t, c.body) // must not fail Load (AC29)
			_, _, err := cfg.ResolveImportIDProperty("fx")
			if err == nil {
				t.Fatalf("expected a wrong-shape error for %q", c.name)
			}
			if !strings.Contains(err.Error(), "import") {
				t.Errorf("error should name the import setting: %v", err)
			}
		})
	}
}

func TestResolveImportIDProperty_BadBlockDoesNotBreakLoad(t *testing.T) {
	// A wrong-shaped import block must still load (so other commands are
	// unaffected -- AC29); only gtms import surfaces the error.
	_, err := LoadFromBytes([]byte(importBase + "import:\n  id-property:\n    - not-a-map\n"))
	if err != nil {
		t.Fatalf("a bad import block must not break config.Load: %v", err)
	}
}
