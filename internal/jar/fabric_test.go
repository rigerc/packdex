package jar

import (
	"maps"
	"reflect"
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func need(rng string, side model.Side) model.Requirement {
	return model.Requirement{Range: rng, Side: side}
}

func TestReadFabric(t *testing.T) {
	deep := zipOf(t, map[string]string{fabricJSON: `{"id":"deep-lib","version":"3","provides":["old-deep"]}`})
	inner := zipOf(t, map[string]string{
		fabricJSON: `{"id":"inner-lib","version":"1.0.10","jars":[{"file":"META-INF/jars/deep.jar"}],"depends":{"never":"*"}}`, "META-INF/jars/deep.jar": deep,
	})
	older := zipOf(t, map[string]string{fabricJSON: `{"id":"inner-lib","version":"1.0.9"}`})
	files := map[string]string{
		// As in Sodium and Fabric API, with the line break that many descriptions have.
		fabricJSON: "\xef\xbb\xbf" + `{"schemaVersion":1,"id":"my-mod","name":"My Mod","version":"0.8.15+mc1.21.1","description":"two
lines \" and	a tab","environment":"client","provides":["indium"],
			"depends":{"minecraft":["1.21","1.21.1"],"fabricloader":">=0.16.0","fabric-api":"*","lib":">=1.21- <1.21.2-","odd":"${v}"},
			"breaks":{"embeddium":"*"},"jars":[{"file":"META-INF/jars/a.jar"},{"file":"META-INF/jars/b.jar"}]}`,
		"META-INF/jars/a.jar": inner, "META-INF/jars/b.jar": older,
		neoForgeToml: modOf("neo", "1"),
	}
	path := writeJar(t, zipOf(t, files))
	client := model.SideClient
	want := Metadata{
		Name: "My Mod", Mods: map[string]string{"my-mod": "0.8.15+mc1.21.1"},
		Nested: map[string]string{"indium": "0.8.15+mc1.21.1", "inner-lib": "1.0.10", "deep-lib": "3", "old-deep": "3"},
		Requires: map[string][]model.Requirement{
			"minecraft": {need("1.21 || 1.21.1", client)}, "fabricloader": {need(">=0.16.0", client)},
			"fabric-api": {need("", client)}, "lib": {need(">=1.21- <1.21.2-", client)}, "odd": {need("", client)},
		},
	}
	for _, name := range []string{model.LoaderFabric, model.LoaderQuilt} {
		if got, err := Read(path, name); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if got, err := Read(path, model.LoaderNeoForge); err != nil || !maps.Equal(got.Mods, map[string]string{"neo": "1"}) {
		t.Errorf("neoforge: %+v, %v", got, err)
	}
}

func TestReadQuilt(t *testing.T) {
	path := writeJar(t, zipOf(t, map[string]string{
		quiltJSON: `{"schema_version":1,"quilt_loader":{"group":"org.example","id":"q_mod","version":"2.0","metadata":{"name":"Q"},
			"provides":[{"id":"org.example:lib","version":"1.5"},"flamingo"],"jars":["n.jar"],
			"depends":["org.quiltmc:qsl",{"id":"quilt_loader","versions":">=0.20"},{"id":"bare","versions":"1.2.3"},{"id":"wild","versions":"1.2.x"},
				{"id":"list","versions":["=1","2"]},{"id":"both","versions":{"all":[">=1","<2"]}},{"id":"either","versions":{"any":["=1","=3"]},"environment":"client"},
				{"id":"deep","versions":{"all":[{"any":["1"]},"2"]}},{"id":"maybe","optional":true},{"id":"sodium","unless":"indium"},[{"id":"x"},{"id":"y"}]]},
			"minecraft":{"environment":"*"}}`,
		fabricJSON: `{"id":"fabric-side","version":"1"}`,
		"n.jar":    zipOf(t, map[string]string{fabricJSON: `{"id":"nested","version":"1"}`}),
	}))
	both := model.SideBoth
	want := Metadata{
		Name: "Q", Mods: map[string]string{"q_mod": "2.0"}, Nested: map[string]string{"lib": "1.5", "flamingo": "2.0", "nested": "1"},
		Requires: map[string][]model.Requirement{
			"qsl": {need("", both)}, "quilt_loader": {need(">=0.20", both)}, "bare": {need("^1.2.3", both)}, "wild": {need("1.2.x", both)},
			"list": {need("=1 || ^2", both)}, "both": {need(">=1", both), need("<2", both)}, "either": {need("=1 || =3", model.SideClient)}, "deep": {need("", both)},
		},
	}
	if got, err := Read(path, model.LoaderQuilt); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := Read(path, model.LoaderFabric); err != nil || got.Mods["fabric-side"] != "1" {
		t.Errorf("fabric: %+v, %v", got, err)
	}
}

func TestReadBrokenJSON(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"not json":      {fabricJSON: "{"},
		"wrong range":   {fabricJSON: `{"id":"a","depends":{"b":1}}`},
		"missing jar":   {fabricJSON: `{"id":"a","jars":[{"file":"no.jar"}]}`},
		"bad nested":    {fabricJSON: `{"id":"a","jars":[{"file":"x.jar"}]}`, "x.jar": "junk"},
		"quilt":         {quiltJSON: `[]`},
		"quilt depends": {quiltJSON: `{"quilt_loader":{"id":"a","depends":[1]}}`},
		"quilt range":   {quiltJSON: `{"quilt_loader":{"id":"a","depends":[{"id":"b","versions":1}]}}`},
		"quilt gives":   {quiltJSON: `{"quilt_loader":{"id":"a","provides":[1]}}`},
	} {
		got, err := Read(writeJar(t, zipOf(t, files)), model.LoaderQuilt)
		if model.CodeOf(err) != model.CodeIntegrity || got.Nested != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if got, err := Read(writeJar(t, zipOf(t, map[string]string{"a": "b"})), model.LoaderFabric); err != nil || len(got.Mods) != 0 || got.Nested == nil {
		t.Errorf("a plain library: %+v, %v", got, err)
	}
	if _, err := Read(writeJar(t, "x"), "rift"); model.CodeOf(err) != model.CodeManifestInvalid {
		t.Errorf("unknown loader: %v", err)
	}
}

func FuzzPlainJSON(f *testing.F) {
	f.Add([]byte("{\"id\":\"a\\\n\",\"depends\":[]}"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = parseFabric(plainJSON(data))
		_, _ = parseQuilt(plainJSON(data))
	})
}
