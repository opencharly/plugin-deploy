package command_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/opencharly/sdk/plugintest"
	"github.com/opencharly/spec/callerror"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

// core is core's side of a call. It holds one local document, knows the boxes and candies of three
// repositories, and answers for a node of the document only as the document stands (D-ROLE-7).
type core struct {
	pb.UnimplementedCharlyServer
	mu      sync.Mutex
	local   string            // the local document
	project string            // the project's document, when the call has one
	boxes   map[string]string // the body of a node, by the import value that reaches it and its name
	moved   []string          // the realizations and transitions asked for
	written int               // the puts that changed the document
	fails   string            // the move to this state fails
	refuses string            // a document with this text is `invalid`
	puts    int               // the puts so far
	between map[int]func()    // what another command does right before the put of that number
}

func digest(s string) spec.Digest {
	sum := sha256.Sum256([]byte(s))
	return spec.Digest("sha256:" + hex.EncodeToString(sum[:]))
}

func (h *core) Get(_ context.Context, in *pb.GetInput) (*pb.GetOutput, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var key spec.StoreKeyWire
	if err := json.Unmarshal(in.GetGet(), &key); err != nil {
		return nil, err
	}
	var value spec.StoreValueWire
	switch {
	case key.LocalDocument != nil:
		value.LocalDocument = &spec.LocalDocument{Content: spec.Base64(base64.StdEncoding.EncodeToString([]byte(h.local))), Read: digest(h.local)}
	case key.Document != nil:
		report := spec.DocumentReport{File: "charly.yml", Node: []spec.NodePlace{}, Reference: &[]spec.ReferencePlace{}}
		for name := range tree(h.project) {
			if name != "repo" && name != "import" {
				report.Node = append(report.Node, spec.NodePlace{Name: spec.Ref(name), Line: 1, Column: 1})
			}
		}
		value.Document = &[]spec.DocumentReport{report}
	default:
		return nil, callerror.Errorf("invalid", "no such store for this command")
	}
	answer, err := json.Marshal(value)
	return &pb.GetOutput{Get: answer}, err
}

func (h *core) Put(_ context.Context, in *pb.PutInput) (*pb.PutOutput, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.puts++
	if act := h.between[h.puts]; act != nil {
		act()
	}
	var put spec.PutInputWire
	if err := json.Unmarshal(in.GetPut(), &put); err != nil {
		return nil, err
	}
	if put.LocalDocument.Read != digest(h.local) {
		return nil, callerror.Errorf("conflict", "the local document has changed")
	}
	content, err := base64.StdEncoding.DecodeString(string(put.LocalDocument.Content))
	if err != nil {
		return nil, err
	}
	if h.refuses != "" && strings.Contains(string(content), h.refuses) {
		return nil, callerror.Errorf("invalid", "the document does not load")
	}
	h.local, h.written = string(content), h.written+1
	answer, err := json.Marshal(spec.PutOutput{Digest: digest(h.local)})
	return &pb.PutOutput{Put: answer}, err
}

// Project answers with the body of the node. A deployment mounts what its box mounts, as core's defaults
// make it.
func (h *core) Project(_ context.Context, in *pb.ProjectInput) (*pb.ProjectOutput, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var ask spec.ProjectInput
	if err := json.Unmarshal(in.GetProject(), &ask); err != nil {
		return nil, err
	}
	kind, body := h.node(string(ask.Identity))
	if body == nil {
		return nil, callerror.Errorf("not_found", "%s is no node of the call", ask.Identity)
	}
	if from, ok := body["from"].(string); ok && kind != "candy" {
		_, box := h.node(from)
		mounts, _ := body["mount"].(map[string]any)
		all := map[string]any{}
		for key := range object(box["mount"]) {
			all[key] = map[string]any{}
		}
		for _, more := range []map[string]any{object(object(box["default"])["mount"]), mounts} {
			for key, mount := range more {
				all[key] = object(mount)
			}
		}
		if len(all) > 0 {
			body = maps.Clone(body)
			body["mount"] = all
		}
	}
	answer, err := json.Marshal(spec.Resolved{Kind: spec.Word(kind), Digest: digest(string(ask.Identity)), Value: body})
	return &pb.ProjectOutput{Project: answer}, err
}

// node finds a node in the project, then in the local document, then behind an import of one of them.
func (h *core) node(name string) (string, map[string]any) {
	for _, document := range []map[string]any{tree(h.project), tree(h.local)} {
		if at := object(document[name]); at != nil {
			for _, kind := range []string{"pod", "vm", "local"} {
				if body := object(at[kind]); body != nil {
					return kind, body
				}
			}
			return "candy", at
		}
		namespace, inner, _ := strings.Cut(name, ".")
		value := object(document["import"])[namespace]
		if path := object(value)["path"]; path != nil {
			value = path
		}
		if body, ok := h.boxes[fmt.Sprintf("%v %s", value, inner)]; ok {
			at := tree(body)
			for _, kind := range []string{"pod", "vm", "local"} {
				if node := object(at[kind]); node != nil {
					return kind, node
				}
			}
			return "candy", at
		}
	}
	return "", nil
}

func (h *core) Transition(_ context.Context, in *pb.TransitionInput) (*pb.TransitionOutput, error) {
	var ask spec.TransitionRequest
	if err := json.Unmarshal(in.GetTransition(), &ask); err != nil {
		return nil, err
	}
	return &pb.TransitionOutput{Transition: []byte("{}")}, h.move(ask.Identity, ask.To, in.GetHeaderJson())
}

// Realize says a line and answers a venue, as the driver of a pod does through core.
func (h *core) Realize(in *pb.RealizeInput, to pb.Charly_RealizeServer) error {
	var ask spec.NodeRequest
	if err := json.Unmarshal(in.GetRealize(), &ask); err != nil {
		return err
	}
	if err := h.move(ask.Identity, "realized", in.GetHeaderJson()); err != nil {
		return err
	}
	said := base64.StdEncoding.EncodeToString([]byte("the driver of " + string(ask.Identity) + " says hello\n"))
	for _, arm := range []string{`{"resize":{"height":24,"width":80}}`, fmt.Sprintf(`{"chunk":{"stream":"stdout","data":%q}}`, said)} {
		if err := to.Send(&pb.StreamFrame{StreamJson: []byte(arm)}); err != nil {
			return err
		}
	}
	return to.Send(&pb.StreamFrame{ReplyJson: []byte(`{"venue":{"container":{"driver":"podman","name":"x"},"access":["exec"]}}`)})
}

// move notes that a deployment is asked to be in a state, under the key of its kind.
func (h *core) move(identity spec.Ref, state string, headerJSON []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var header struct{ Key string }
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return err
	}
	kind, body := h.node(string(identity))
	if body == nil || header.Key != "kind:"+kind {
		return callerror.Errorf("not_found", "%s %s is no node of the call", header.Key, identity)
	}
	if state == h.fails {
		return callerror.Errorf("unavailable", "the engine does not answer")
	}
	h.moved = append(h.moved, string(identity)+" "+state)
	return nil
}

func tree(document string) map[string]any {
	var out map[string]any
	if err := yaml.Unmarshal([]byte(document), &out); err != nil {
		panic(err)
	}
	return out
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// call runs `charly deploy` with the arguments in the plugin's own process, and returns its output, its
// errors and its exit status.
// words turns the words typed after `deploy` into the config core builds from the command table (D-CLI-8).
func words(t *testing.T, args []string) spec.Opaque {
	t.Helper()
	if len(args) == 0 {
		t.Fatalf("no word after deploy")
	}
	switch args[0] {
	case "del":
		if len(args) != 2 {
			t.Fatalf("del takes a name: %v", args)
		}
		return spec.Opaque{"del": spec.Opaque{"name": args[1]}}
	case "add":
		arg := spec.Opaque{"kind": "pod"}
		var place []string
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--kind", "--connect":
				i++
				arg[strings.TrimPrefix(args[i-1], "--")] = args[i]
			case "--require":
				i++
				list, _ := arg["require"].([]any)
				arg["require"] = append(list, args[i])
			default:
				place = append(place, args[i])
			}
		}
		if len(place) != 1 && len(place) != 2 {
			t.Fatalf("add takes a name, and a box: %v", args)
		}
		arg["name"] = place[0]
		if len(place) == 2 {
			arg["box"] = place[1]
		}
		return spec.Opaque{"add": arg}
	}
	t.Fatalf("no command %q", args[0])
	return nil
}

func call(t *testing.T, plugin pb.CharlyClient, root string, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	return callConfig(t, plugin, root, words(t, args))
}

// callConfig calls the run row with the config it is given, as core would send it.
func callConfig(t *testing.T, plugin pb.CharlyClient, root string, config spec.Opaque) (stdout, stderr string, status int) {
	t.Helper()
	stream, err := plugin.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"config": config, "directory": "/"}
	if root != "" {
		request["repo_root"] = root
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	header := `{"call_id":"` + id + `","key":"subcommand:deploy","project":"sha256:` + strings.Repeat("b", 64) + `","deadline":"1m"}`
	if err := stream.Send(&pb.TerminalFrame{HeaderJson: []byte(header), CallId: id, InputJson: input}); err != nil {
		t.Fatal(err)
	}
	output := map[string]string{}
	for {
		frame, err := stream.Recv()
		if err != nil {
			t.Fatalf("receive: %v", err)
		}
		var message struct {
			Chunk struct{ Stream, Data string }
			Exit  *struct {
				Status int `json:"exit_status"`
			}
		}
		if err := json.Unmarshal(frame.GetStreamJson(), &message); err != nil {
			t.Fatal(err)
		}
		if message.Exit != nil {
			return output["stdout"], output["stderr"], message.Exit.Status
		}
		data, err := base64.StdEncoding.DecodeString(message.Chunk.Data)
		if err != nil {
			t.Fatal(err)
		}
		output[message.Chunk.Stream] += string(data)
	}
}

const site = `repo: example/site
import:
    arch: '@github.com/opencharly/arch:v2026.276.1200'
    lab: {path: ../lab}
web-box:
    description: The shop.
    mount:
        data: {path: /data}
        cache: {path: /cache}
    default: {mount: {cache: {name: shared-cache}}}
taken: {pod: {description: The project's own pod., from: web-box}}
`

// begin starts the plugin against a core with the local document, in the project site or outside one.
func begin(t *testing.T, local string, inside bool) (*core, pb.CharlyClient, string) {
	t.Helper()
	h := &core{local: local, boxes: map[string]string{
		"@github.com/opencharly/arch:v2026.276.1200 shell": "{description: A shell.}",
		"@github.com/opencharly/arch:latest shell":         "{description: The newest shell.}",
		"@git.example.org/team/tools:main jq":              "{description: The jq processor.}",
		"@git.example.org/team/tools:main make":            "{description: The make tool.}",
	}}
	root := ""
	if inside {
		root = filepath.Join(t.TempDir(), "site")
		if err := os.Mkdir(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "charly.yml"), []byte(site), 0o644); err != nil {
			t.Fatal(err)
		}
		h.project = site
		h.boxes[root+" web-box"] = site[strings.Index(site, "    description: The shop."):strings.Index(site, "taken:")]
		h.boxes["../lab bench"] = "{description: A bench.}" // the project's import, and the one the command writes
		h.boxes[filepath.Join(filepath.Dir(root), "lab")+" bench"] = h.boxes["../lab bench"]
	}
	return h, plugintest.Start(t, "../cmd/serve", h), root
}

func expect(t *testing.T, h *core, want string, moved ...string) {
	t.Helper()
	if h.local != want {
		t.Errorf("the local document is\n%s\nwant\n%s", h.local, want)
	}
	if !slices.Equal(h.moved, moved) {
		t.Errorf("core was asked for %q, want %q", h.moved, moved)
	}
}

func succeed(t *testing.T, plugin pb.CharlyClient, root string, args ...string) string {
	t.Helper()
	out, said, status := call(t, plugin, root, args...)
	if status != 0 {
		t.Fatalf("deploy %q: exit %d: %s", args, status, said)
	}
	return out
}

func refuse(t *testing.T, plugin pb.CharlyClient, root, want string, args ...string) {
	t.Helper()
	if _, said, status := call(t, plugin, root, args...); status == 0 || !strings.Contains(said, want) {
		t.Errorf("deploy %q: exit %d: %q, want an error with %q", args, status, said, want)
	}
}

func TestABoxOfTheProjectIsDeployedFromItsDirectory(t *testing.T) {
	h, plugin, root := begin(t, "# this machine\nport_range: {from: 41000, to: 42000} # free here\n", true)
	succeed(t, plugin, root, "add", "web", "web-box")
	expect(t, h, `# this machine
port_range: {from: 41000, to: 42000} # free here
import:
  site:
    path: `+root+`
web:
  pod:
    description: The shop.
    from: site.web-box
    mount:
      data:
        host: $CHARLY_DATA_HOME/volume/web--data
shared-cache:
  volume:
    description: The volume shared-cache, first mounted by web.
    host: $CHARLY_DATA_HOME/volume/shared-cache
`, "web realized")

	// A second deployment uses the import and the shared volume that are there.
	before := h.local
	succeed(t, plugin, root, "add", "--kind", "vm", "web-2", "web-box")
	expect(t, h, before+`web-2:
  vm:
    description: The shop.
    from: site.web-box
    mount:
      data:
        host: $CHARLY_DATA_HOME/volume/web-2--data
`, "web realized", "web-2 realized")
}

func TestABoxOfARepositoryIsImportedAtItsTag(t *testing.T) {
	for _, c := range []struct{ box, value, ref string }{
		{"opencharly/arch:shell", "'@github.com/opencharly/arch:latest'", "arch-2.shell"}, // the project's `arch` is another tag
		{"opencharly/arch@v2026.276.1200:shell", "'@github.com/opencharly/arch:v2026.276.1200'", "arch.shell"},
		{"arch.shell", "'@github.com/opencharly/arch:v2026.276.1200'", "arch.shell"},
		{"git.example.org/team/tools@main:jq", "'@git.example.org/team/tools:main'", "tools.jq"},
	} {
		h, plugin, root := begin(t, "", true)
		succeed(t, plugin, root, "add", "one", c.box)
		namespace, _, _ := strings.Cut(c.ref, ".")
		if !strings.HasPrefix(h.local, "import:\n  "+namespace+": "+c.value+"\n") || !strings.Contains(h.local, "from: "+c.ref+"\n") {
			t.Errorf("%s:\n%s", c.box, h.local)
		}
	}
}

func TestABoxBehindAPathOfTheProjectIsImportedByItsWholePath(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	succeed(t, plugin, root, "add", "one", "lab.bench")
	if want := "    path: " + filepath.Join(filepath.Dir(root), "lab") + "\n"; !strings.Contains(h.local, want) {
		t.Errorf("no %q in\n%s", want, h.local)
	}
}

func TestOutsideAProjectTheLocalDocumentNamesTheBox(t *testing.T) {
	h, plugin, _ := begin(t, "import:\n    a: '@github.com/opencharly/arch:latest'\n", false)
	succeed(t, plugin, "", "add", "one", "a.shell")
	expect(t, h, `import:
    a: '@github.com/opencharly/arch:latest'
one:
    pod:
        description: The newest shell.
        from: a.shell
`, "one realized")
}

func TestALocalDeploymentHasAConnectionAndCandies(t *testing.T) {
	h, plugin, _ := begin(t, "", false)
	succeed(t, plugin, "", "add", "laptop", "--connect", "shell", "--require", "git.example.org/team/tools@main:jq", "--require", "git.example.org/team/tools@main:make")
	succeed(t, plugin, "", "add", "server", "--connect", "{ssh: {host: 10.0.0.4}}", "--require", "tools.jq")
	expect(t, h, `import:
  tools: '@git.example.org/team/tools:main'
laptop:
  local:
    description: The jq processor.
    connect:
      shell: {}
    require:
      - tools.jq
      - tools.make
server:
  local:
    description: The jq processor.
    connect: {ssh: {host: 10.0.0.4}}
    require:
      - tools.jq
`, "laptop realized", "server realized")
}

func TestATakenNameWritesNothing(t *testing.T) {
	const local = "mine: {pod: {description: Mine., from: a.shell}}\n"
	h, plugin, root := begin(t, local, true)
	refuse(t, plugin, root, "taken is already a node of charly.yml", "add", "taken", "web-box")
	refuse(t, plugin, root, "mine is already a node of the local document", "add", "mine", "web-box")
	refuse(t, plugin, root, "mine is already a node of the local document", "add", "mine", "--connect", "shell", "--require", "web-box")
	expect(t, h, local)
	if h.written != 0 {
		t.Errorf("the document was written %d times", h.written)
	}
}

func TestTheNameAloneStartsWhatIsThere(t *testing.T) {
	const local = "import:\n    a: '@github.com/opencharly/arch:latest'\nmine: {pod: {description: Mine., from: a.shell}}\n"
	h, plugin, root := begin(t, local, true)
	succeed(t, plugin, root, "add", "mine")
	expect(t, h, local, "mine realized")
	// The volumes of the project's own deployment are placed by the project; a shared one is this machine's.
	succeed(t, plugin, root, "add", "taken")
	expect(t, h, local+`shared-cache:
    volume:
        description: The volume shared-cache, first mounted by taken.
        host: $CHARLY_DATA_HOME/volume/shared-cache
`, "mine realized", "taken realized")
	refuse(t, plugin, root, "nobody is no node of the call", "add", "nobody")
}

func TestABoxIsNoDeployment(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	const want = "web-box is a box, and no deployment; `charly deploy add <name> web-box` makes one from it"
	refuse(t, plugin, root, want, "add", "web-box")
	refuse(t, plugin, root, want, "del", "web-box")
	expect(t, h, "") // its shared volume is not placed either
}

func TestOfTwoWithOneNameTheProjectsIsMeant(t *testing.T) {
	const local = "taken: {pod: {description: This machine's., from: web-box}}\nshared-cache: {volume: {description: Shared.}}\n"
	h, plugin, root := begin(t, local, true)
	succeed(t, plugin, root, "add", "taken")
	succeed(t, plugin, root, "del", "taken")
	expect(t, h, local, "taken realized", "taken absent")
}

func TestAPlacedVolumeStaysWhereItIs(t *testing.T) {
	const local = `web:
    pod:
        description: The shop.
        from: web-box
        mount:
            data: {host: /srv/shop} # the large disk
            logs: {path: /log, type: volume}
            state: {path: /state, type: encrypted}
shared-cache: {volume: {description: Shared., host: /srv/cache}}
`
	h, plugin, root := begin(t, local, true)
	succeed(t, plugin, root, "add", "web")
	expect(t, h, strings.Replace(local, "type: encrypted}", "type: encrypted, host: $CHARLY_DATA_HOME/volume/web--state}", 1), "web realized")
}

// TestAnImportedDeploymentGetsNoHost: the deployment is the project's import, not the local document's, so the
// implicit volume's host has no body to be written into, and nothing is written.
// TestDelOfAnImportedDeploymentForgetsNothing: the local document does not write the deployment, so del takes
// nothing out of it and the import stays.
func TestDelOfAnImportedDeploymentForgetsNothing(t *testing.T) {
	const local = "import:\n  a: '@github.com/opencharly/arch:latest'\n"
	h, plugin, root := begin(t, local, true)
	h.boxes["@github.com/opencharly/arch:v2026.276.1200 mypod"] = "{pod: {description: An imported pod.}}"
	succeed(t, plugin, root, "del", "arch.mypod")
	expect(t, h, local, "arch.mypod absent")
}

func TestAnImportedDeploymentGetsNoHost(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	h.boxes["@github.com/opencharly/arch:v2026.276.1200 mypod"] = "{pod: {description: An imported pod., mount: {data: {path: /data}}}}"
	succeed(t, plugin, root, "add", "arch.mypod")
	expect(t, h, "", "arch.mypod realized")
}

// TestAMountNamedForAProjectNodePlacesNoVolume: the project's document writes the volume, so the local one does
// not place a top-level node of that name.
func TestAMountNamedForAProjectNodePlacesNoVolume(t *testing.T) {
	const local = `web:
    pod:
        description: The shop.
        mount:
            data: {name: taken}
`
	h, plugin, root := begin(t, local, true)
	succeed(t, plugin, root, "add", "web")
	expect(t, h, local, "web realized")
}

func TestADottedVolumeNameInTheDocumentIsNotPlaced(t *testing.T) {
	const local = `a:
    pod:
        description: The shop.
        from: web-box
        mount:
            data: {name: a.vol}
    a.vol:
        volume: {description: Inner., host: /srv/a}
`
	h, plugin, root := begin(t, local, true)
	succeed(t, plugin, root, "add", "a")
	// The dotted name is the inner volume of `a`, already in the document; only the shared volume is placed.
	expect(t, h, local+`shared-cache:
    volume:
        description: The volume shared-cache, first mounted by a.
        host: $CHARLY_DATA_HOME/volume/shared-cache
`, "a realized")
}

func TestAFailedStartIsStartedAgainByItsName(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	h.fails = "realized"
	refuse(t, plugin, root, "`charly deploy add web` starts it again", "add", "web", "web-box")
	written := h.local
	h.fails = ""
	succeed(t, plugin, root, "add", "web")
	expect(t, h, written, "web realized")
}

// TestWhatTheDriverSaysIsNoAnswer: it is on stderr, and the answer of the command alone on stdout.
func TestWhatTheDriverSaysIsNoAnswer(t *testing.T) {
	_, plugin, root := begin(t, "", true)
	stdout, stderr, status := call(t, plugin, root, "add", "web", "web-box")
	if status != 0 || !strings.HasSuffix(stdout, "web: running\n") || strings.Contains(stdout, "hello") || stderr != "the driver of web says hello\n" {
		t.Errorf("stdout %q, stderr %q, exit status %d", stdout, stderr, status)
	}
}

func TestARefusedDocumentIsLeftAsItWas(t *testing.T) {
	const local = "port_range: {from: 41000, to: 42000}\n"
	h, plugin, root := begin(t, local, true)
	h.refuses = "from: site.web-box"
	refuse(t, plugin, root, "the document does not load", "add", "web", "web-box")
	expect(t, h, local)
	refuse(t, plugin, root, "arch-2.nothing is no node of the call", "add", "web", "opencharly/arch:nothing")
	expect(t, h, local)
}

func TestAChangeInBetweenIsKept(t *testing.T) {
	const other = "other: {volume: {description: Another command's.}}\n"
	// before the import is written, and before the deployment is, when another command takes the import out again
	for put, now := range map[int]string{1: "# mine\n" + other, 2: other} {
		h, plugin, root := begin(t, "# mine\n", true)
		h.between = map[int]func(){put: func() { h.local = now }}
		succeed(t, plugin, root, "add", "one", "arch.shell")
		expect(t, h, now+`import:
  arch: '@github.com/opencharly/arch:v2026.276.1200'
one:
  pod:
    description: A shell.
    from: arch.shell
`, "one realized")
	}
}

func TestANameTakenInBetweenStaysTheOther(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	const other = "web: {volume: {description: Another command's.}}\n"
	h.between = map[int]func(){2: func() { h.local = other }}
	refuse(t, plugin, root, "web is already a node of the local document", "add", "web", "web-box")
	expect(t, h, other)
}

func TestAnUndoThatFindsAnotherWriteLeavesIt(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	const other = "other: {volume: {description: Another command's.}}\n"
	h.between = map[int]func(){2: func() { h.local = other }} // the undo, after the import was written
	_, said, status := call(t, plugin, root, "add", "one", "git.example.org/team/tools@main:absent")
	if status == 0 || !strings.Contains(said, "is no node of the call") {
		t.Fatalf("exit %d: %q", status, said)
	}
	if strings.Contains(said, "conflict") || strings.Contains(said, "the local document has changed") {
		t.Errorf("the undo's conflict is reported: %q", said)
	}
	expect(t, h, other)
}

func TestManyCommandsAtOnceLoseNothing(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	const n = 12
	t.Run("at once", func(t *testing.T) {
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				succeed(t, plugin, root, "add", fmt.Sprintf("web-%d", i), "web-box")
				if i%2 == 1 {
					succeed(t, plugin, root, "del", fmt.Sprintf("web-%d", i))
				}
			})
		}
	})
	left := tree(h.local)
	for i := range n {
		if _, ok := left[fmt.Sprintf("web-%d", i)]; ok != (i%2 == 0) {
			t.Errorf("web-%d in the document: %v", i, ok)
		}
	}
	if len(object(left["import"])) != 1 || len(h.moved) != n+n/2 {
		t.Errorf("imports %v, transitions %q", left["import"], h.moved)
	}
}

func TestDelRemovesFirstAndThenForgets(t *testing.T) {
	h, plugin, root := begin(t, "# this machine\nimport:\n  spare: '@github.com/opencharly/spare:main'\n", true)
	succeed(t, plugin, root, "add", "web", "web-box")
	succeed(t, plugin, root, "add", "one", "arch.shell")
	written := h.local
	h.fails = "absent"
	refuse(t, plugin, root, "the engine does not answer", "del", "web")
	if h.local != written {
		t.Errorf("a deployment that still runs is gone from the document:\n%s", h.local)
	}
	h.fails = ""
	succeed(t, plugin, root, "del", "web")
	expect(t, h, `# this machine
import:
  spare: '@github.com/opencharly/spare:main'
  arch: '@github.com/opencharly/arch:v2026.276.1200'
shared-cache:
  volume:
    description: The volume shared-cache, first mounted by web.
    host: $CHARLY_DATA_HOME/volume/shared-cache
one:
  pod:
    description: A shell.
    from: arch.shell
`, "web realized", "one realized", "web absent")
	written = h.local
	if out := succeed(t, plugin, root, "del", "taken"); !strings.Contains(out, "charly.yml still writes it") || h.local != written {
		t.Errorf("%q\n%s", out, h.local)
	}
}

func TestDelOfALocalDeploymentWithNoImport(t *testing.T) {
	h, plugin, root := begin(t, "mine: {pod: {description: Mine.}}\n", true)
	succeed(t, plugin, root, "del", "mine")
	expect(t, h, "", "mine absent")
}

func TestDelTakesTheLastImportWithItsOnlyUser(t *testing.T) {
	h, plugin, root := begin(t, "import:\n  a: '@github.com/opencharly/arch:latest'\nmine: {pod: {description: Mine., from: a.shell}}\n", true)
	succeed(t, plugin, root, "del", "mine")
	expect(t, h, "", "mine absent")
}

func TestARepositoryNamedWithADigitIsImportedAsRepo(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	h.boxes["@github.com/opencharly/123:latest shell"] = "{description: A numbered repository.}"
	succeed(t, plugin, root, "add", "one", "opencharly/123:shell")
	expect(t, h, `import:
  repo-123: '@github.com/opencharly/123:latest'
one:
  pod:
    description: A numbered repository.
    from: repo-123.shell
`, "one realized")
}

func TestARepositoryWhoseNameHasNoLetterIsImportedAsRepo(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	h.boxes["@github.com/opencharly/...:latest shell"] = "{description: A repository named with dots.}"
	succeed(t, plugin, root, "add", "one", "opencharly/...:shell")
	expect(t, h, `import:
  repo-: '@github.com/opencharly/...:latest'
one:
  pod:
    description: A repository named with dots.
    from: repo-.shell
`, "one realized")
}

func TestWhatIsNoCallSaysHowToCall(t *testing.T) {
	h, plugin, root := begin(t, "", true)
	// The command line itself (the word, a missing name, the kind's word, --help) is core's by the definition
	// (D-CLI-8); the plugin refuses an add whose arguments it cannot take, and the values its arguments carry.
	for _, arg := range []spec.Opaque{
		{"name": "web", "connect": "shell"},
		{"name": "web", "require": []string{"x"}},
		{"name": "web", "box": "web-box", "connect": "shell", "require": []string{"x"}},
	} {
		if _, said, status := callConfig(t, plugin, root, spec.Opaque{"add": arg}); status == 0 || !strings.Contains(said, "deploy add: a box, or --connect with --require") {
			t.Errorf("add %v: exit %d: %q", arg, status, said)
		}
	}
	if _, said, status := callConfig(t, plugin, root, spec.Opaque{"add": spec.Opaque{"name": "web", "connect": "[", "require": []string{"x"}}}); status == 0 || !strings.Contains(said, "--connect:") {
		t.Errorf("a bad --connect: exit %d: %q", status, said)
	}
	if _, said, status := callConfig(t, plugin, root, spec.Opaque{"add": spec.Opaque{"name": "web", "connect": " ", "require": []string{"x"}}}); status == 0 || !strings.Contains(said, "--connect: it has no value") {
		t.Errorf("a blank --connect: exit %d: %q", status, said)
	}
	refuse(t, plugin, root, `--kind is pod or vm, not "local"`, "add", "web", "web-box", "--kind", "local")
	// The plugin fills in no kind: core fills the schema's default (D-CLI-8).
	if _, said, status := callConfig(t, plugin, root, spec.Opaque{"add": spec.Opaque{"name": "web", "box": "web-box", "kind": ""}}); status == 0 || !strings.Contains(said, `--kind is pod or vm, not ""`) {
		t.Errorf("an empty kind: exit %d: %q", status, said)
	}
	refuse(t, plugin, root, "is not a name", "add", "Web", "web-box")
	for _, ref := range []string{"arch:shell", "opencharly/arch@:shell", "opencharly/arch:"} {
		refuse(t, plugin, root, "is not <owner>/<name>[@<tag>]:<box>", "add", "web", ref)
	}
	expect(t, h, "")
}
