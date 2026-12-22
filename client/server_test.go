package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestPointUnitMovesOldServer(t *testing.T) {
	unit := "[Service]\nExecStart=/opt/wcp/wcp-server -data-dir /var/lib/wcp " +
		"-addr 127.0.0.1:8081\nRestart=on-failure\n"
	got, err := pointUnit(unit, "/opt/wcp/bin/wcp")
	if err != nil {
		t.Fatal(err)
	}
	want := "ExecStart=/opt/wcp/bin/wcp --server -data-dir /var/lib/wcp " +
		"-addr 127.0.0.1:8081\n"
	if !strings.Contains(got, want) || !strings.Contains(got, "Restart=on-failure") {
		t.Errorf("pointUnit = %q", got)
	}
}

func TestPointUnitQuotesUserServe(t *testing.T) {
	unit := "ExecStart=\"/home/a b/.local/bin/wcp\" serve --background " +
		"--data-dir /home/a/d\n"
	got, err := pointUnit(unit, "/home/a b/.local/share/wcp/server/wcp")
	if err != nil {
		t.Fatal(err)
	}
	want := "ExecStart=\"/home/a b/.local/share/wcp/server/wcp\" serve " +
		"--background --data-dir /home/a/d\n"
	if got != want {
		t.Errorf("pointUnit = %q, want %q", got, want)
	}
}

func TestReadServeArgs(t *testing.T) {
	words := splitWords(`"/x/wcp" serve --background --port 9000 --data-dir /d`)
	exe, dir, addr, tailnet := readServeArgs(words)
	if exe != "/x/wcp" || dir != "/d" || addr != ":9000" || !tailnet {
		t.Errorf("got %q %q %q %v", exe, dir, addr, tailnet)
	}
	words = splitWords("/opt/wcp/wcp-server -data-dir /var/lib/wcp -addr 127.0.0.1:8081")
	exe, dir, addr, tailnet = readServeArgs(words)
	if exe != "/opt/wcp/wcp-server" || dir != "/var/lib/wcp" ||
		addr != "127.0.0.1:8081" || tailnet {
		t.Errorf("got %q %q %q %v", exe, dir, addr, tailnet)
	}
}

func TestRouteServer(t *testing.T) {
	for typed, want := range map[string][]string{
		"get server":            {routeServer, "get"},
		"server stop":           {routeServer, "stop"},
		"update server beta":    {routeServer, "update", "beta"},
		"server update --force": {routeServer, "update", "--force"},
		"stop client":           {"stop", "client"},
		"update beta":           {"--update", "--beta"},
		"setup server -d":       {routeServer, "setup", "-d"},
		"server rm":             {routeServer, "rm"},
	} {
		got, _ := route(strings.Fields(typed))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("route(%q) = %q, want %q", typed, got, want)
		}
	}
}

func TestServeForm(t *testing.T) {
	for typed, want := range map[string]string{
		"serve":                           "wcp setup server",
		"serve --install --port 9000":     "wcp setup server -d --port 9000",
		"serve --uninstall":               "wcp rm server",
		"serve --background --data-dir d": "",
	} {
		if got := oldForm(strings.Fields(typed)); got != want {
			t.Errorf("oldForm(%q) = %q, want %q", typed, got, want)
		}
	}
}

func TestCutLinkParam(t *testing.T) {
	for text, want := range map[string]string{
		"https://dash.cloudflare.com/argotunnel?aud=": "aud",
		"https://example.com/?a=1&b=":                 "b",
		"https://example.com/?aud=x":                  "",
		"see https://example.com/?aud=":               "",
		"a=":                                          "",
	} {
		if got := cutLinkParam(text); got != want {
			t.Errorf("cutLinkParam(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestSetupShouldRun(t *testing.T) {
	steps := func(opts setupOptions) string {
		s := &systemSetup{setupOptions: opts}
		var ran []string
		started := s.start == ""
		for _, step := range setupSteps {
			started = started || step.name == stepList(s.start)[0]
			if s.shouldRun(step.name, started) {
				ran = append(ran, step.name)
			}
		}
		return strings.Join(ran, ",")
	}
	for _, c := range []struct {
		opts setupOptions
		want string
	}{
		{setupOptions{only: "fetch-server,up"}, "copy,up"},
		{setupOptions{start: "routes"}, "routes,verify"},
		{setupOptions{start: "serve", skip: "tunnel"}, "serve,routes,verify"},
		{setupOptions{skip: "install-req,adopt,serve,tunnel,routes,verify"},
			"copy,generate,up"},
	} {
		if got := steps(c.opts); got != c.want {
			t.Errorf("%+v ran %s, want %s", c.opts, got, c.want)
		}
	}
}
