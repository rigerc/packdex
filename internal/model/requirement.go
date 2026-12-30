package model

// Requirement is what a jar demands of another mod, the loader or Minecraft.
type Requirement struct {
	Range string // Maven version range; "" accepts every version
	Side  Side   // SideClient or SideServer when only that side needs it, else SideBoth
}

// AppliesTo reports whether the requirement holds on a side.
func (r Requirement) AppliesTo(side Side) bool {
	return r.Side == "" || r.Side == SideBoth || r.Side == side
}
