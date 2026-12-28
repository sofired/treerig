package settings

// settings.toml is issue #79 (#46): these test titles are this package's own.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/layout"
	"github.com/sofired/treerig/internal/registry/registrytest"
)

// mapGetenv adapts a map to layout.Getenv, so a test can fix an environment
// without touching the process's real one.
func mapGetenv(values map[string]string) layout.Getenv {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

// requireErrorContains fails t unless err is non-nil and its message
// contains substr.
func requireErrorContains(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), substr) {
		t.Fatalf("err = %v, want it to contain %q", err, substr)
	}
}

func TestParse(t *testing.T) {
	t.Run("accepts an empty file, applying every default", func(t *testing.T) {
		got, err := Parse([]byte(""), "settings.toml")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Router.Port != nil {
			t.Errorf("Router.Port = %v, want nil", got.Router.Port)
		}
	})

	t.Run("accepts a valid [router] port", func(t *testing.T) {
		got, err := Parse([]byte("[router]\nport = 8080\n"), "settings.toml")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Router.Port == nil || *got.Router.Port != 8080 {
			t.Errorf("Router.Port = %v, want 8080", got.Router.Port)
		}
	})

	t.Run("rejects an unknown top-level key, naming the file", func(t *testing.T) {
		_, err := Parse([]byte("color = \"blue\"\n"), "/x/settings.toml")
		requireErrorContains(t, err, "/x/settings.toml is not a valid settings.toml:")
		requireErrorContains(t, err, `Unrecognized key: "color"`)
	})

	t.Run("rejects an unknown key inside [router]", func(t *testing.T) {
		_, err := Parse([]byte("[router]\nport = 80\nhost = \"x\"\n"), "settings.toml")
		requireErrorContains(t, err, `router: Unrecognized key: "host"`)
	})

	t.Run("rejects a port of the wrong type", func(t *testing.T) {
		_, err := Parse([]byte("[router]\nport = \"80\"\n"), "settings.toml")
		requireErrorContains(t, err, "router.port: Invalid input: expected number, received string")
	})

	t.Run("rejects a port outside 1-65535", func(t *testing.T) {
		_, err := Parse([]byte("[router]\nport = 0\n"), "settings.toml")
		requireErrorContains(t, err, "router.port:")

		_, err = Parse([]byte("[router]\nport = 70000\n"), "settings.toml")
		requireErrorContains(t, err, "router.port:")
	})

	t.Run("reports a TOML syntax error naming the file", func(t *testing.T) {
		_, err := Parse([]byte("[router\n"), "/x/settings.toml")
		requireErrorContains(t, err, "/x/settings.toml is not valid TOML:")
	})
}

func TestLoad(t *testing.T) {
	t.Run("resolves a missing file to the zero value, not an error", func(t *testing.T) {
		got, err := Load(filepath.Join(registrytest.TempDir(t), "settings.toml"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.Router.Port != nil {
			t.Errorf("Router.Port = %v, want nil", got.Router.Port)
		}
	})

	t.Run("loads and validates a file that exists", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		path := filepath.Join(dir, "settings.toml")
		if err := writeFile(path, "[router]\nport = 9090\n"); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.Router.Port == nil || *got.Router.Port != 9090 {
			t.Errorf("Router.Port = %v, want 9090", got.Router.Port)
		}
	})

	t.Run("names the file when it exists but cannot be read", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads a file whatever its mode")
		}
		dir := registrytest.TempDir(t)
		path := filepath.Join(dir, "settings.toml")
		if err := os.WriteFile(path, []byte("[router]\nport = 9090\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if err == nil || !strings.HasPrefix(err.Error(), "Could not read "+path+": ") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("refuses a directory where the file belongs", func(t *testing.T) {
		path := filepath.Join(registrytest.TempDir(t), "settings.toml")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if err == nil || !strings.HasPrefix(err.Error(), "Refusing to read "+path+": it is not a regular file.") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("names the file and the key in a malformed file's error", func(t *testing.T) {
		dir := registrytest.TempDir(t)
		path := filepath.Join(dir, "settings.toml")
		if err := writeFile(path, "[router]\nport = -1\n"); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		requireErrorContains(t, err, path+" is not a valid settings.toml:")
		requireErrorContains(t, err, "router.port:")
	})
}

func TestResolveRouterPort(t *testing.T) {
	t.Run("defaults to 80 when neither the environment nor the file set a port", func(t *testing.T) {
		home := registrytest.TempDir(t)
		got, err := ResolveRouterPort(mapGetenv(nil), home)
		if err != nil {
			t.Fatalf("ResolveRouterPort: %v", err)
		}
		want := PortResolution{Port: 80, Source: PortDefault, SettingsPath: layout.SettingsPathFrom(home)}
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("prefers the settings file over the default", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := writeFile(layout.SettingsPathFrom(home), "[router]\nport = 8080\n"); err != nil {
			t.Fatal(err)
		}
		got, err := ResolveRouterPort(mapGetenv(nil), home)
		if err != nil {
			t.Fatalf("ResolveRouterPort: %v", err)
		}
		if got.Port != 8080 || got.Source != PortFile {
			t.Errorf("got %+v, want port 8080 from the file", got)
		}
	})

	t.Run("prefers TREERIG_ROUTER_PORT over the settings file", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := writeFile(layout.SettingsPathFrom(home), "[router]\nport = 8080\n"); err != nil {
			t.Fatal(err)
		}
		env := mapGetenv(map[string]string{layout.RouterPortEnv: "9090"})
		got, err := ResolveRouterPort(env, home)
		if err != nil {
			t.Fatalf("ResolveRouterPort: %v", err)
		}
		if got.Port != 9090 || got.Source != PortEnv {
			t.Errorf("got %+v, want port 9090 from the environment", got)
		}
	})

	t.Run("reports TREERIG_ROUTER_PORT's own error, never reaching the file", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := writeFile(layout.SettingsPathFrom(home), "[router]\nport = 8080\n"); err != nil {
			t.Fatal(err)
		}
		env := mapGetenv(map[string]string{layout.RouterPortEnv: "not-a-port"})
		_, err := ResolveRouterPort(env, home)
		requireErrorContains(t, err, `TREERIG_ROUTER_PORT must be a port number between 1 and 65535, not "not-a-port".`)
	})

	t.Run("reports the settings file's own error when it is malformed", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := writeFile(layout.SettingsPathFrom(home), "[router]\nport = \"nope\"\n"); err != nil {
			t.Fatal(err)
		}
		_, err := ResolveRouterPort(mapGetenv(nil), home)
		requireErrorContains(t, err, "is not a valid settings.toml:")
	})
}

func TestPortSourceString(t *testing.T) {
	t.Run("names each source", func(t *testing.T) {
		cases := []struct {
			source PortSource
			want   string
		}{
			{PortDefault, "the default"},
			{PortFile, "the settings file"},
			{PortEnv, "TREERIG_ROUTER_PORT"},
		}
		for _, c := range cases {
			if got := c.source.String(); got != c.want {
				t.Errorf("%v.String() = %q, want %q", c.source, got, c.want)
			}
		}
	})
}

// writeFile writes contents to path, creating its parent directory first.
func writeFile(path, contents string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(contents), 0o600)
}

func TestPortResolutionDescribe(t *testing.T) {
	t.Run("names the port, its source and the settings file", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			in   PortResolution
			want string
		}{
			{"from the environment", PortResolution{Port: 8080, Source: PortEnv, SettingsPath: "/b/settings.toml"}, "port 8080 from TREERIG_ROUTER_PORT (overriding /b/settings.toml)"},
			{"from the file", PortResolution{Port: 8080, Source: PortFile, SettingsPath: "/b/settings.toml"}, "port 8080 from /b/settings.toml"},
			{"the default", PortResolution{Port: 80, Source: PortDefault, SettingsPath: "/b/settings.toml"}, "port 80 by default (/b/settings.toml sets none)"},
		} {
			if got := tc.in.Describe(); got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
			}
		}
	})
}

func TestPortsRange(t *testing.T) {
	t.Run("an empty file leaves the range unset", func(t *testing.T) {
		got, err := Parse([]byte(""), "settings.toml")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Ports.Range != nil {
			t.Errorf("Ports.Range = %v, want nil", got.Ports.Range)
		}
	})

	t.Run("reads a valid [ports] range", func(t *testing.T) {
		got, err := Parse([]byte("[ports]\nrange = \"30000-30999\"\n"), "settings.toml")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Ports.Range == nil || *got.Ports.Range != (layout.PortRange{Low: 30000, High: 30999}) {
			t.Errorf("Ports.Range = %v, want 30000-30999", got.Ports.Range)
		}
	})

	for name, value := range map[string]string{
		"not a range":       "many",
		"low above high":    "30000-29999",
		"privileged low":    "80-30000",
		"high out of range": "30000-70000",
		"a sign":            "+30000-30999",
	} {
		t.Run("rejects "+name, func(t *testing.T) {
			_, err := Parse([]byte("[ports]\nrange = \""+value+"\"\n"), "/x/settings.toml")
			requireErrorContains(t, err, "/x/settings.toml is not a valid settings.toml:")
			requireErrorContains(t, err, "ports.range: must be <low>-<high>")
		})
	}

	t.Run("rejects a number where the string belongs", func(t *testing.T) {
		_, err := Parse([]byte("[ports]\nrange = 30000\n"), "settings.toml")
		requireErrorContains(t, err, "ports.range")
	})

	t.Run("rejects an unknown key inside [ports]", func(t *testing.T) {
		_, err := Parse([]byte("[ports]\nlow = 1\n"), "settings.toml")
		requireErrorContains(t, err, `Unrecognized key: "low"`)
	})
}

func TestResolvePortRange(t *testing.T) {
	t.Run("is the default with no settings file", func(t *testing.T) {
		got, err := ResolvePortRange(registrytest.TempDir(t))
		if err != nil || got != layout.DefaultPortRange {
			t.Fatalf("ResolvePortRange = %v, %v; want %v", got, err, layout.DefaultPortRange)
		}
	})

	t.Run("is the file's range when it sets one", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("[ports]\nrange = \"31000-31099\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ResolvePortRange(home)
		if err != nil || got != (layout.PortRange{Low: 31000, High: 31099}) {
			t.Fatalf("ResolvePortRange = %v, %v; want 31000-31099", got, err)
		}
	})

	t.Run("reports an invalid file", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("[ports]\nrange = \"x\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolvePortRange(home); err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestRouterMode(t *testing.T) {
	t.Run("leaves the mode unset for an empty file", func(t *testing.T) {
		got, err := Parse([]byte(""), "settings.toml")
		if err != nil || got.Router.Mode != "" {
			t.Fatalf("Parse = %+v, %v", got, err)
		}
	})

	t.Run("accepts host and bridge", func(t *testing.T) {
		for _, mode := range []string{ModeHost, ModeBridge} {
			got, err := Parse([]byte("[router]\nmode = \""+mode+"\"\n"), "settings.toml")
			if err != nil || got.Router.Mode != mode {
				t.Fatalf("Parse(%s) = %+v, %v", mode, got, err)
			}
		}
	})

	t.Run("accepts a mode beside a port", func(t *testing.T) {
		got, err := Parse([]byte("[router]\nport = 8080\nmode = \"bridge\"\n"), "settings.toml")
		if err != nil || got.Router.Mode != ModeBridge || got.Router.Port == nil || *got.Router.Port != 8080 {
			t.Fatalf("Parse = %+v, %v", got, err)
		}
	})

	t.Run("rejects any other value, naming the key and the allowed ones", func(t *testing.T) {
		for _, value := range []string{`"auto"`, `"HOST"`, `""`, `1`} {
			_, err := Parse([]byte("[router]\nmode = "+value+"\n"), "settings.toml")
			requireErrorContains(t, err, "router.mode")
		}
		_, err := Parse([]byte("[router]\nmode = \"vm\"\n"), "settings.toml")
		requireErrorContains(t, err, `must be "host" or "bridge"`)
	})
}

func TestResolveRouterMode(t *testing.T) {
	t.Run("is empty with no settings file, meaning detect it", func(t *testing.T) {
		got, err := ResolveRouterMode(registrytest.TempDir(t))
		if err != nil || got != "" {
			t.Fatalf("ResolveRouterMode = %q, %v", got, err)
		}
	})

	t.Run("is the file's mode when it sets one", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("[router]\nmode = \"bridge\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ResolveRouterMode(home)
		if err != nil || got != ModeBridge {
			t.Fatalf("ResolveRouterMode = %q, %v", got, err)
		}
	})

	t.Run("reports an invalid file", func(t *testing.T) {
		home := registrytest.TempDir(t)
		if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("[router]\nmode = \"vm\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveRouterMode(home); err == nil {
			t.Fatal("expected an error")
		}
	})
}

// TestLoadRequiresAFilePrivateToYou pins that settings.toml, which sets the
// router's port and the range ports are allocated from, is read only when it
// is a regular file of the user's that its group and others cannot write: one
// another user created in the treerig root while it was writable stays theirs
// after the root is fixed.
func TestLoadRequiresAFilePrivateToYou(t *testing.T) {
	const contents = "[router]\nport = 9090\n"
	write := func(t *testing.T, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(registrytest.TempDir(t), "settings.toml")
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("accepts a file only its owner can write", func(t *testing.T) {
		for _, mode := range []os.FileMode{0o600, 0o644} {
			got, err := Load(write(t, mode))
			if err != nil {
				t.Fatalf("mode %04o: %v", mode, err)
			}
			if got.Router.Port == nil || *got.Router.Port != 9090 {
				t.Fatalf("mode %04o: Router.Port = %v, want 9090", mode, got.Router.Port)
			}
		}
	})

	t.Run("refuses a file its group or others can write, without applying it", func(t *testing.T) {
		path := write(t, 0o664)
		got, err := Load(path)
		requireErrorContains(t, err, "Refusing to read "+path+": it can be written by its group or others (mode 0664)")
		requireErrorContains(t, err, "If you wrote it, check that it says only what you wrote, then run chmod go-w '"+path+"'; otherwise delete it.")
		if got.Router.Port != nil {
			t.Fatalf("a refused file set the port to %d", *got.Router.Port)
		}
	})

	t.Run("refuses a file another user owns", func(t *testing.T) {
		path := write(t, 0o600)
		previous := euid
		euid = func() int { return os.Geteuid() + 1 }
		t.Cleanup(func() { euid = previous })
		_, err := Load(path)
		requireErrorContains(t, err, "Refusing to read "+path+": it is owned by uid ")
		requireErrorContains(t, err, "Delete it if you did not write it. If you did, check that it says only what you wrote before you change its owner back to you with chown.")
	})

	t.Run("refuses a symbolic link, even to a file that would pass", func(t *testing.T) {
		link := filepath.Join(registrytest.TempDir(t), "settings.toml")
		if err := os.Symlink(write(t, 0o600), link); err != nil {
			t.Fatal(err)
		}
		_, err := Load(link)
		requireErrorContains(t, err, "Refusing to read "+link+": it is a symbolic link.")
	})

	t.Run("the resolvers refuse it too, before using any of it", func(t *testing.T) {
		home := registrytest.TempDir(t)
		path := filepath.Join(home, "settings.toml")
		if err := os.WriteFile(path, []byte("[ports]\nrange = \"31000-31099\"\n[router]\nmode = \"bridge\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o666); err != nil {
			t.Fatal(err)
		}
		_, err := ResolvePortRange(home)
		requireErrorContains(t, err, "Refusing to read "+path)
		_, err = ResolveRouterMode(home)
		requireErrorContains(t, err, "Refusing to read "+path)
		_, err = ResolveRouterPort(mapGetenv(nil), home)
		requireErrorContains(t, err, "Refusing to read "+path)
	})
}
