package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// settingsPlaces are the places in settings.json that hold unslop's entries,
// in the order update reports them.
var settingsPlaces = []string{"permissions.allow", "permissions.deny", "hooks.Stop"}

// settingsChange is what merging unslop's settings.json entries into the
// project's adds and removes, by place.
type settingsChange struct {
	add, remove map[string][]string
	adopted     int // entries the project had that unslop now ships too
}

func (c settingsChange) empty() bool {
	return len(c.add) == 0 && len(c.remove) == 0
}

// mergeSettings brings unslop's entries in newContent into the project's
// settings.json: it adds the missing ones and removes the ones unslop wrote
// (base) but no longer ships. Every other key and entry is left alone, in its
// order. merged is nil when nothing needs to change.
func mergeSettings(local, newContent []byte, base map[string][]string) (merged []byte, change settingsChange, err error) {
	localEntries, err := settingsEntries(local)
	if err != nil {
		return nil, change, err
	}
	newEntries, err := settingsEntries(newContent)
	if err != nil {
		return nil, change, fmt.Errorf("unslop's settings.json: %w", err)
	}
	change = settingsChange{add: map[string][]string{}, remove: map[string][]string{}}
	for _, place := range settingsPlaces {
		for _, entry := range newEntries[place] {
			switch {
			case !slices.Contains(localEntries[place], entry):
				change.add[place] = append(change.add[place], entry)
			case !slices.Contains(base[place], entry):
				change.adopted++
			}
		}
		for _, entry := range base[place] {
			if !slices.Contains(newEntries[place], entry) && slices.Contains(localEntries[place], entry) {
				change.remove[place] = append(change.remove[place], entry)
			}
		}
	}
	if change.empty() {
		return nil, change, nil
	}

	tree, err := parseJSON(local)
	if err != nil {
		return nil, change, err
	}
	newTree, err := parseJSON(newContent)
	if err != nil {
		return nil, change, fmt.Errorf("unslop's settings.json: %w", err)
	}
	for _, place := range []string{"permissions.allow", "permissions.deny"} {
		if len(change.add[place]) == 0 && len(change.remove[place]) == 0 {
			continue
		}
		permissions, err := tree.ensureMember("permissions", '{')
		if err != nil {
			return nil, change, err
		}
		rules, err := permissions.ensureMember(strings.TrimPrefix(place, "permissions."), '[')
		if err != nil {
			return nil, change, err
		}
		rules.array = slices.DeleteFunc(rules.array, func(rule *jsonNode) bool {
			return slices.ContainsFunc(change.remove[place], rule.isString)
		})
		for _, rule := range change.add[place] {
			rules.array = append(rules.array, &jsonNode{scalar: jsonString(rule)})
		}
	}
	if len(change.add["hooks.Stop"]) > 0 || len(change.remove["hooks.Stop"]) > 0 {
		if err := mergeStopHooks(tree, newTree, change); err != nil {
			return nil, change, err
		}
	}
	var out bytes.Buffer
	tree.write(&out, "")
	out.WriteByte('\n')
	return out.Bytes(), change, nil
}

// mergeStopHooks removes the Stop hooks unslop dropped, along with any
// matcher left empty, and appends each new one in a matcher of its own,
// copied from unslop's settings.json.
func mergeStopHooks(tree, newTree *jsonNode, change settingsChange) error {
	hooks, err := tree.ensureMember("hooks", '{')
	if err != nil {
		return err
	}
	stop, err := hooks.ensureMember("Stop", '[')
	if err != nil {
		return err
	}
	stop.array = slices.DeleteFunc(stop.array, func(matcher *jsonNode) bool {
		matcherHooks := matcher.member("hooks")
		if matcherHooks == nil {
			return false
		}
		matcherHooks.array = slices.DeleteFunc(matcherHooks.array, func(hook *jsonNode) bool {
			command := hook.member("command")
			return command != nil && slices.ContainsFunc(change.remove["hooks.Stop"], command.isString)
		})
		return len(matcherHooks.array) == 0
	})
	for _, command := range change.add["hooks.Stop"] {
		hook := newTree.findStopHook(command)
		if hook == nil {
			return fmt.Errorf("unslop's settings.json has no Stop hook %s", command)
		}
		stop.array = append(stop.array, &jsonNode{kind: '{', members: []jsonMember{
			{key: "hooks", value: &jsonNode{kind: '[', array: []*jsonNode{hook}}},
		}})
	}
	return nil
}

// findStopHook returns the hook object in hooks.Stop that runs command.
func (n *jsonNode) findStopHook(command string) *jsonNode {
	stop := n.member("hooks").member("Stop")
	if stop == nil {
		return nil
	}
	for _, matcher := range stop.array {
		for _, hook := range matcher.member("hooks").elements() {
			if c := hook.member("command"); c != nil && c.isString(command) {
				return hook
			}
		}
	}
	return nil
}

// jsonNode is a JSON value that keeps its object keys in their order, so an
// edited settings.json differs from the project's only where it was edited
// (and in whitespace). kind is '{' or '[' for objects and arrays; a scalar
// holds its encoded text.
type jsonNode struct {
	kind    byte
	members []jsonMember
	array   []*jsonNode
	scalar  string
}

type jsonMember struct {
	key   string
	value *jsonNode
}

func parseJSON(content []byte) (*jsonNode, error) {
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	node, err := parseJSONValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one JSON value")
	}
	return node, nil
}

func parseJSONValue(dec *json.Decoder) (*jsonNode, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		node := &jsonNode{kind: '{'}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := parseJSONValue(dec)
			if err != nil {
				return nil, err
			}
			node.members = append(node.members, jsonMember{key: key.(string), value: value})
		}
		_, err := dec.Token() // the closing brace
		return node, err
	case json.Delim('['):
		node := &jsonNode{kind: '['}
		for dec.More() {
			value, err := parseJSONValue(dec)
			if err != nil {
				return nil, err
			}
			node.array = append(node.array, value)
		}
		_, err := dec.Token() // the closing bracket
		return node, err
	}
	switch value := token.(type) {
	case string:
		return &jsonNode{scalar: jsonString(value)}, nil
	case json.Number:
		return &jsonNode{scalar: string(value)}, nil
	case bool:
		return &jsonNode{scalar: strconv.FormatBool(value)}, nil
	case nil:
		return &jsonNode{scalar: "null"}, nil
	}
	return nil, fmt.Errorf("unexpected JSON token %v", token)
}

// jsonString encodes s as a JSON string without escaping <, > and &, so a
// command like `a && b` stays readable.
func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(err) // encoding a string can't fail
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// member returns the value of key in an object, or nil. It's safe to call on
// nil, so lookups can chain.
func (n *jsonNode) member(key string) *jsonNode {
	if n == nil {
		return nil
	}
	for _, m := range n.members {
		if m.key == key {
			return m.value
		}
	}
	return nil
}

func (n *jsonNode) elements() []*jsonNode {
	if n == nil {
		return nil
	}
	return n.array
}

// ensureMember returns the value of key in an object, adding an empty object
// or array at the end when the key is missing.
func (n *jsonNode) ensureMember(key string, kind byte) (*jsonNode, error) {
	if n.kind != '{' {
		return nil, fmt.Errorf("expected an object holding %q", key)
	}
	if value := n.member(key); value != nil {
		if value.kind != kind {
			return nil, fmt.Errorf("%q has an unexpected type", key)
		}
		return value, nil
	}
	value := &jsonNode{kind: kind}
	n.members = append(n.members, jsonMember{key: key, value: value})
	return value, nil
}

func (n *jsonNode) isString(s string) bool {
	return n.kind == 0 && n.scalar == jsonString(s)
}

// write encodes n with 2-space indentation, like json.MarshalIndent.
func (n *jsonNode) write(out *bytes.Buffer, indent string) {
	switch n.kind {
	case '{':
		if len(n.members) == 0 {
			out.WriteString("{}")
			return
		}
		out.WriteString("{\n")
		for i, m := range n.members {
			out.WriteString(indent + "  " + jsonString(m.key) + ": ")
			m.value.write(out, indent+"  ")
			if i < len(n.members)-1 {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
		}
		out.WriteString(indent + "}")
	case '[':
		if len(n.array) == 0 {
			out.WriteString("[]")
			return
		}
		out.WriteString("[\n")
		for i, value := range n.array {
			out.WriteString(indent + "  ")
			value.write(out, indent+"  ")
			if i < len(n.array)-1 {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
		}
		out.WriteString(indent + "]")
	default:
		out.WriteString(n.scalar)
	}
}
