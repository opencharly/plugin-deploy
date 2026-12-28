// Package command is `charly deploy`: it writes this machine's deployments into the local document and
// asks core to start and to remove them.
package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/opencharly/sdk"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

// Serve answers the `run` row of `subcommand:deploy`.
func Serve(stream pb.Charly_RunServer) error { return sdk.ServeCommand(stream, "deploy", run) }

const usage = `usage: charly deploy add <name>
       charly deploy add <name> <box> [--kind vm]
       charly deploy add <name> --connect <venue> --require <candy>...
       charly deploy del <name>`

// the target states of a transition this command asks for
const (
	running = "running"
	absent  = "absent"
)

var name = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`) // #Name

func run(ctx context.Context, c sdk.Command) error {
	var kind, connect string
	var require []string
	flags := flag.NewFlagSet("deploy", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&kind, "kind", "pod", "")
	flags.StringVar(&connect, "connect", "", "")
	flags.Func("require", "", func(candy string) error { require = append(require, candy); return nil })
	var words []string
	for args := c.Args; len(args) > 0; {
		if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
			return say(c.Stdout, usage)
		} else if err != nil {
			return fmt.Errorf("%w\n%s", err, usage)
		}
		if args = flags.Args(); len(args) > 0 { // a flag may follow a word
			words, args = append(words, args[0]), args[1:]
		}
	}
	core, err := sdk.ExecutorForInvoke(ctx, "")
	if err != nil {
		return err
	}
	h := &host{Command: c, core: core}
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	switch {
	case len(words) == 2 && words[0] == "del" && len(set) == 0:
		return h.del(ctx, words[1])
	case len(words) == 2 && words[0] == "add" && len(set) == 0:
		return h.start(ctx, words[1])
	case len(words) == 3 && words[0] == "add" && !set["connect"] && !set["require"]:
		return h.addBox(ctx, words[1], kind, words[2])
	case len(words) == 2 && words[0] == "add" && set["connect"] && set["require"] && !set["kind"]:
		return h.addLocal(ctx, words[1], connect, require)
	}
	return errors.New(usage)
}

func say(w io.Writer, format string, a ...any) error {
	_, err := fmt.Fprintf(w, format+"\n", a...)
	return err
}

// host is one call of the command.
type host struct {
	sdk.Command
	core *sdk.Executor
}

// addBox writes a deployment that starts from a box and starts it.
func (h *host) addBox(ctx context.Context, deployment, kind, box string) error {
	if kind != "pod" && kind != "vm" {
		return fmt.Errorf("--kind is pod or vm, not %q", kind)
	}
	return h.add(ctx, deployment, kind, []string{box}, func(refs []string) *yaml.Node {
		return mapping("from", text(refs[0]))
	})
}

// addLocal writes a deployment of candies on a machine that is there already, and starts it.
func (h *host) addLocal(ctx context.Context, deployment, connect string, candies []string) error {
	venue, err := parse(connect)
	if err != nil {
		return fmt.Errorf("--connect: %w", err)
	}
	if venue.Kind == yaml.ScalarNode { // a venue without settings
		venue = mapping(venue.Value, mapping())
	}
	return h.add(ctx, deployment, "local", candies, func(refs []string) *yaml.Node {
		list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, ref := range refs {
			list.Content = append(list.Content, text(ref))
		}
		return mapping("connect", venue, "require", list)
	})
}

// add writes a deployment built from the nodes the call names, with the imports these need and the
// description of the first one (D-DOC-4), and starts it.
func (h *host) add(ctx context.Context, deployment, kind string, from []string, body func(refs []string) *yaml.Node) error {
	if !name.MatchString(deployment) {
		return fmt.Errorf("%q is not a name: lower-case letters, digits and single dashes, a letter first", deployment)
	}
	p, err := h.project(ctx)
	if err != nil {
		return err
	}
	if file, taken := p.file[deployment]; taken {
		return fmt.Errorf("%s is already a node of %s", deployment, file)
	}
	sources := make([]source, len(from))
	for i, ref := range from {
		if sources[i], err = p.find(ref); err != nil {
			return err
		}
	}
	// The imports come first: core answers for a node only when the call has its repository.
	refs := make([]string, len(sources))
	imports := func(root *yaml.Node) error {
		if child(root, deployment) != nil {
			return fmt.Errorf("%s is already a node of the local document; `charly deploy add %[1]s` starts it", deployment)
		}
		for i, s := range sources {
			refs[i] = s.link(root, p)
		}
		return nil
	}
	undo, err := h.update(ctx, imports)
	if err != nil {
		return err
	}
	described, err := h.core.Project(ctx, sources[0].asked(refs[0]))
	if err == nil {
		_, err = h.update(ctx, func(root *yaml.Node) error {
			if err := imports(root); err != nil { // again: another command may have changed the document
				return err
			}
			about, _ := described.Value["description"].(string)
			deployed := mapping("description", text(about))
			deployed.Content = append(deployed.Content, body(refs).Content...)
			set(root, deployment, mapping(kind, deployed))
			return nil
		})
	}
	if err != nil {
		return errors.Join(err, undo(ctx))
	}
	if err := say(h.Stdout, "%s: added to the local document, from %s", deployment, strings.Join(refs, ", ")); err != nil {
		return err
	}
	return h.start(ctx, deployment)
}

// deployed is a deployment as core resolves it. The name of a box is refused before anything is written.
func (h *host) deployed(ctx context.Context, deployment string) (spec.Resolved, error) {
	resolved, err := h.core.Project(ctx, deployment)
	if err == nil && resolved.Kind == "candy" {
		err = fmt.Errorf("%s is a box, and no deployment; `charly deploy add <name> %[1]s` makes one from it", deployment)
	}
	return resolved, err
}

// start places the volumes of a deployment that have no place yet, and asks core to realize it.
func (h *host) start(ctx context.Context, deployment string) error {
	resolved, err := h.deployed(ctx, deployment)
	if err != nil {
		return err
	}
	if err := h.place(ctx, deployment, resolved); err != nil {
		return err
	}
	if err := h.move(ctx, deployment, resolved.Kind, running); err != nil {
		return fmt.Errorf("%w\n%s is written, but it does not run; `charly deploy add %[2]s` starts it again", err, deployment)
	}
	return say(h.Stdout, "%s: running", deployment)
}

// del asks core to remove a deployment, and then takes it out of the local document.
func (h *host) del(ctx context.Context, deployment string) error {
	p, err := h.project(ctx)
	if err != nil {
		return err
	}
	resolved, err := h.deployed(ctx, deployment)
	if err != nil {
		return err
	}
	if err := h.move(ctx, deployment, resolved.Kind, absent); err != nil {
		return err
	}
	if file, ok := p.file[deployment]; ok {
		return say(h.Stdout, "%s: removed; %s still writes it", deployment, file)
	}
	if _, err := h.update(ctx, func(root *yaml.Node) error {
		remove(root, deployment)
		return nil
	}); err != nil {
		return err
	}
	return say(h.Stdout, "%s: removed", deployment)
}

func (h *host) move(ctx context.Context, deployment string, kind spec.Word, to string) error {
	return h.core.Transition(ctx, "kind:"+string(kind), spec.TransitionRequest{Identity: spec.Ref(deployment), To: to})
}

// place writes where the volumes of a deployment are, for each that has no place yet (D-DOC-4).
func (h *host) place(ctx context.Context, deployment string, resolved spec.Resolved) error {
	mounts, _ := resolved.Value["mount"].(map[string]any)
	if len(mounts) == 0 {
		return nil
	}
	p, err := h.project(ctx)
	if err != nil {
		return err
	}
	_, projects := p.file[deployment]
	_, err = h.update(ctx, func(root *yaml.Node) error {
		body := child(root, deployment, string(resolved.Kind))
		for _, key := range slices.Sorted(maps.Keys(mounts)) {
			mount, _ := mounts[key].(map[string]any)
			volume, _ := mount["name"].(string)
			_, placed := mount["host"]
			switch _, known := p.file[volume]; {
			case volume != "" && !known && !strings.Contains(volume, ".") && child(root, volume) == nil:
				set(root, volume, mapping("volume", mapping(
					"description", text("The volume "+volume+", first mounted by "+deployment+"."),
					"host", text("$CHARLY_DATA_HOME/volume/"+volume))))
			// The engine keeps a volume of the type `volume` itself, and a project says itself where its
			// deployment's own volumes are.
			case volume == "" && !placed && mount["type"] != "volume" && !projects && body != nil:
				set(ensure(ensure(body, "mount"), key), "host", text("$CHARLY_DATA_HOME/volume/"+deployment+"--"+key))
			}
		}
		return nil
	})
	return err
}
