package manifest

import (
	"bytes"

	"github.com/pelletier/go-toml/v2/unstable"
)

// item is one table header or key/value of a document, with its byte offsets.
type item struct {
	path     []string // full key path from the document root
	header   bool
	array    bool // [[...]]
	inline   bool // written inside an inline table
	section  int  // index of the enclosing header, -1 at the root
	keyStart int
	lastPart int // start of the last part of the key as written
	keyEnd   int
	end      int // end of the value, or of the key for headers
}

// index lists every header and key/value of a document that the decoder has
// already accepted.
func index(src []byte) ([]item, error) {
	var p unstable.Parser
	p.Reset(src)
	var items []item
	var table []string
	section := -1
	for p.NextExpression() {
		node := p.Expression()
		switch node.Kind {
		case unstable.Table, unstable.ArrayTable:
			it := keyItem(node.Key())
			it.header, it.array, it.section = true, node.Kind == unstable.ArrayTable, -1
			it.end = it.keyEnd
			table = it.path
			section = len(items)
			items = append(items, it)
		case unstable.KeyValue:
			items = appendKeyValue(items, node, table, section, false)
		}
	}
	return items, p.Error()
}

func appendKeyValue(items []item, node *unstable.Node, prefix []string, section int, inline bool) []item {
	it := keyItem(node.Key())
	it.path = append(append([]string(nil), prefix...), it.path...)
	it.section, it.inline = section, inline
	it.end = int(node.Raw.Offset + node.Raw.Length)
	items = append(items, it)
	if value := node.Value(); value.Kind == unstable.InlineTable {
		children := value.Children()
		for children.Next() {
			if child := children.Node(); child.Kind == unstable.KeyValue {
				items = appendKeyValue(items, child, it.path, section, true)
			}
		}
	}
	return items
}

func keyItem(parts unstable.Iterator) item {
	it := item{
		path: nil, header: false, array: false, inline: false, section: -1,
		keyStart: -1, lastPart: 0, keyEnd: 0, end: 0,
	}
	for parts.Next() {
		part := parts.Node()
		it.path = append(it.path, string(part.Data))
		if it.keyStart < 0 {
			it.keyStart = int(part.Raw.Offset)
		}
		it.lastPart = int(part.Raw.Offset)
		it.keyEnd = int(part.Raw.Offset + part.Raw.Length)
	}
	return it
}

// valueStart skips the "=" that follows a key.
func valueStart(src []byte, keyEnd int) int {
	i := keyEnd
	for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '=') {
		i++
	}
	return i
}

func lineStart(src []byte, pos int) int { return bytes.LastIndexByte(src[:pos], '\n') + 1 }

// lineEnd is the offset just after the newline that ends the line at pos.
func lineEnd(src []byte, pos int) int {
	if i := bytes.IndexByte(src[pos:], '\n'); i >= 0 {
		return pos + i + 1
	}
	return len(src)
}

func lineNumber(src []byte, pos int) int { return bytes.Count(src[:pos], []byte{'\n'}) + 1 }
