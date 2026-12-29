package command

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/opencharly/sdk/kit"
	"github.com/opencharly/sdk/yamledit"
	"github.com/opencharly/spec/callerror"
	"github.com/opencharly/spec/spec"
)

// update makes a change in the local document and returns what takes it back. When another command
// wrote the document since it was read, the change is made again in what is there now (D-PROTO-19).
func (h *host) update(ctx context.Context, edit func(root *yaml.Node) error) (undo func(context.Context) error, err error) {
	for {
		value, err := h.core.Get(ctx, spec.StoreKeyWire{LocalDocument: &struct{}{}})
		if err != nil {
			return nil, err
		}
		if value.LocalDocument == nil {
			return nil, errors.New("core answered without the local document")
		}
		before, err := base64.StdEncoding.DecodeString(string(value.LocalDocument.Content))
		if err != nil {
			return nil, fmt.Errorf("the local document: %w", err)
		}
		after, err := yamledit.Edit(before, edit)
		if err != nil {
			return nil, err
		}
		if string(after) == string(before) {
			return func(context.Context) error { return nil }, nil
		}
		written, err := h.put(ctx, after, value.LocalDocument.Read)
		if conflict(err) {
			continue
		}
		return func(ctx context.Context) error {
			if _, err := h.put(ctx, before, written); err != nil && !conflict(err) {
				return err
			}
			return nil // on a conflict the document is another command's by now, and an import it does not need harms nothing
		}, err
	}
}

func (h *host) put(ctx context.Context, content []byte, read spec.Digest) (spec.Digest, error) {
	out, err := h.core.Put(ctx, spec.PutInputWire{Key: struct{}{}, LocalDocument: &spec.LocalDocument{
		Content: spec.Base64(base64.StdEncoding.EncodeToString(content)), Read: read,
	}})
	return out.Digest, err
}

func conflict(err error) bool {
	var said *callerror.Error
	return errors.As(err, &said) && said.Said.Code == "conflict"
}

// remove takes a deployment out of the document, with the imports only it needed.
func remove(root *yaml.Node, deployment string) {
	gone := child(root, deployment)
	cut(root, deployment)
	imports := child(root, "import")
	if gone == nil || imports == nil {
		return
	}
	for _, namespace := range names(imports) {
		if uses(gone, namespace) && !uses(root, namespace) {
			cut(imports, namespace)
		}
	}
	if len(imports.Content) == 0 {
		cut(root, "import")
	}
}

// uses says whether a value of the tree is a reference into the namespace.
func uses(n *yaml.Node, namespace string) bool {
	if n.Kind == yaml.ScalarNode {
		return strings.HasPrefix(n.Value, namespace+".")
	}
	for i, value := range n.Content {
		if (n.Kind != yaml.MappingNode || i%2 == 1) && uses(value, namespace) {
			return true
		}
	}
	return false
}

func parse(value string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(value), &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return nil, errors.New("it has no value")
	}
	return doc.Content[0], nil
}

func text(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// mapping is a mapping of the keys and the nodes that follow each other in pairs.
func mapping(pairs ...any) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i < len(pairs); i += 2 {
		m.Content = append(m.Content, text(pairs[i].(string)), pairs[i+1].(*yaml.Node))
	}
	return m
}

func child(n *yaml.Node, path ...string) *yaml.Node {
	for _, key := range path {
		if n = kit.MappingChild(n, key); n == nil {
			return nil
		}
	}
	return n
}

func set(m *yaml.Node, key string, value *yaml.Node) { kit.SetMappingKey(m, key, value) }

// ensure is the mapping at the key, made when the key has none.
func ensure(m *yaml.Node, key string) *yaml.Node {
	at := child(m, key)
	if at == nil || at.Kind != yaml.MappingNode {
		at = mapping()
		set(m, key, at)
	}
	return at
}

func cut(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i:i], m.Content[i+2:]...)
			return
		}
	}
}

func names(m *yaml.Node) []string {
	var out []string
	for i := 0; m != nil && m.Kind == yaml.MappingNode && i+1 < len(m.Content); i += 2 {
		out = append(out, m.Content[i].Value)
	}
	return out
}
