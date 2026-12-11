package executor

// cloner preserves shared cells, array references, and lexical definition scopes.
type cloner struct {
	cells    map[*bool]*bool
	bindings map[*binding]*binding
	arrays   map[*array]*array
	scopes   map[*scope]*scope
}

func (c *cloner) cell(old *bool) *bool {
	if cell, ok := c.cells[old]; ok {
		return cell
	}

	cell := new(bool)
	*cell = *old
	c.cells[old] = cell
	return cell
}
