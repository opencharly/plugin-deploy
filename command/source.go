package command

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/opencharly/spec/spec"
)

// project is the project the command runs in; outside one it has nothing.
type project struct {
	root string            // its directory
	file map[string]string // the document that writes a node, by the node's name
	tree *yaml.Node        // its root document
}

// project asks core which nodes the project's documents write (D-PROTO-17), and reads its imports.
func (h *host) project(ctx context.Context) (*project, error) {
	p := &project{root: h.RepoRoot, file: map[string]string{}}
	if h.RepoRoot == "" {
		return p, nil
	}
	stored, err := h.core.Get(ctx, spec.StoreKeyWire{Document: &struct{}{}})
	if err != nil {
		return nil, err
	}
	if stored.Document == nil {
		return nil, errors.New("core answered without the project's documents")
	}
	for _, report := range *stored.Document {
		for _, node := range report.Node {
			p.file[string(node.Name)] = string(report.File)
		}
	}
	data, err := os.ReadFile(filepath.Join(h.RepoRoot, "charly.yml"))
	if err != nil {
		return nil, err
	}
	if p.tree, err = parse(string(data)); err != nil {
		return nil, fmt.Errorf("charly.yml: %w", err)
	}
	return p, nil
}

// source is a node a deployment is made from: the repository that has it and its name there. Without a
// repository it is a node the local document reaches by that name already.
type source struct {
	repo *yaml.Node // the value of its import
	base string     // the name of the repository, which its namespace gets
	node string
	call string // the name core knows it by before the local document imports its repository, if it does
}

// a repository on the command line (D-REF-7): <owner>/<name> on GitHub, <host>/<owner>/<name> elsewhere
var repository = regexp.MustCompile(`^(?:([a-z0-9-]+\.[a-z0-9.-]+)/)?([A-Za-z0-9-]+/([A-Za-z0-9_.-]+))$`)

// find reads a node as a person types it: `<repo>[@<tag or rev>]:<name>`, or the name of a node of the call,
// where the project comes before the local document (D-ROLE-7).
func (p *project) find(ref string) (source, error) {
	if at, node, ok := strings.Cut(ref, ":"); ok {
		repo, tag, tagged := strings.Cut(at, "@")
		if !tagged {
			tag = "latest"
		}
		m := repository.FindStringSubmatch(repo)
		if m == nil || tag == "" || node == "" {
			return source{}, fmt.Errorf("%q is not <owner>/<name>[@<tag>]:<box>", ref)
		}
		server := m[1]
		if server == "" {
			server = "github.com"
		}
		return source{repo: text("@" + server + "/" + m[2] + ":" + tag), base: m[3], node: node}, nil
	}
	if _, ok := p.file[ref]; ok {
		base := filepath.Base(p.root)
		if repo := child(p.tree, "repo"); repo != nil {
			base = repo.Value[strings.LastIndex(repo.Value, "/")+1:]
		}
		return source{repo: mapping("path", text(p.root)), base: base, node: ref, call: ref}, nil
	}
	if namespace, node, ok := strings.Cut(ref, "."); ok {
		if value := child(p.tree, "import", namespace); value != nil {
			if path := child(value, "path"); path != nil && !filepath.IsAbs(path.Value) {
				value = mapping("path", text(filepath.Join(p.root, path.Value)))
			}
			return source{repo: value, base: namespace, node: node, call: ref}, nil
		}
	}
	return source{node: ref}, nil
}

// asked is the name to ask core for the node by, when the local document names it ref.
func (s source) asked(ref string) string {
	if s.call != "" {
		return s.call
	}
	return ref
}

// link gives the document the import of the node's repository, unless it is there, and returns the node's
// name in the document. A namespace that means something else, there or in the project, gets a number.
func (s source) link(root *yaml.Node, p *project) string {
	if s.repo == nil {
		return s.node
	}
	base := strings.Trim(strings.Join(strings.FieldsFunc(strings.ToLower(s.base), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}), "-"), "-")
	if base == "" || base[0] < 'a' {
		base = "repo-" + base
	}
	theirs := child(p.tree, "import")
	for i := 1; ; i++ {
		namespace := base
		if i > 1 {
			namespace = fmt.Sprintf("%s-%d", base, i)
		}
		here, there := child(root, "import", namespace), child(theirs, namespace)
		_, node := p.file[namespace]
		switch {
		case child(root, namespace) != nil, node, there != nil && !same(there, s.repo), here != nil && !same(here, s.repo):
			continue
		case here == nil:
			set(ensure(root, "import"), namespace, s.repo)
		}
		return namespace + "." + s.node
	}
}

// same says whether two imports have the same value.
func same(a, b *yaml.Node) bool {
	if x, y := child(a, "path"), child(b, "path"); x != nil && y != nil {
		return x.Value == y.Value
	}
	return a.Kind == yaml.ScalarNode && b.Kind == yaml.ScalarNode && a.Value == b.Value
}
