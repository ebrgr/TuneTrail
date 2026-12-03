package cfg

import "testing"

// TestDefaultAccount275 keeps "default"/"changeme" for a fresh install and honours the overrides.
func TestDefaultAccount275(t *testing.T) {
	c, err := loadConfig(func(string) string { return "" }, "test")
	if err != nil {
		t.Fatal(err)
	}
	if c.defaultUsername != "default" || c.defaultPw != "changeme" {
		t.Fatalf("defaults = %q/%q", c.defaultUsername, c.defaultPw)
	}
	env := map[string]string{DEFAULT_USERNAME_ENV: "maria", DEFAULT_PASSWORD_ENV: "another-secret"}
	c, err = loadConfig(func(k string) string { return env[k] }, "test")
	if err != nil {
		t.Fatal(err)
	}
	if c.defaultUsername != "maria" || c.defaultPw != "another-secret" {
		t.Fatalf("overrides = %q/%q", c.defaultUsername, c.defaultPw)
	}
}
