// Package memory estimates how much Java heap a pack needs from what it
// installs (SPEC section 2.5). It reads nothing and depends on nothing but its
// arguments, so a pack gives the same number on every computer.
package memory

import "github.com/rigerc/packdex/internal/model"

// The constants of the estimate, in MiB. They are chosen by hand, not measured:
// spec/PLAN-memory.md says how to check them.
const (
	clientBase, clientPerMod, clientPerJarMiB = 2048, 12, 3
	serverBase, serverPerMod, serverPerJarMiB = 1536, 8, 2

	clientFloor = 3072
	serverFloor = 2048

	shaders          = 512
	maxResourcePacks = 1024

	// step keeps a small change of the pack from changing the estimate.
	step = 512
)

const mib = 1 << 20

// Contents is what one side of a pack installs.
type Contents struct {
	Mods              int   // jars in mods/
	JarBytes          int64 // their size
	ResourcePackBytes int64
	Shaders           bool
}

// JarMiB is the size of the jars, rounded up.
func (c Contents) JarMiB() int { return toMiB(c.JarBytes) }

// Estimate returns the maximum heap in MiB for one side.
func Estimate(side model.Side, c Contents) int {
	if side == model.SideServer {
		return roundUp(max(serverFloor, serverBase+serverPerMod*c.Mods+serverPerJarMiB*c.JarMiB()))
	}
	need := clientBase + clientPerMod*c.Mods + clientPerJarMiB*c.JarMiB()
	need += min(maxResourcePacks, toMiB(c.ResourcePackBytes))
	if c.Shaders {
		need += shaders
	}
	return roundUp(max(clientFloor, need))
}

// Limit returns the largest heap in MiB that leaves a computer with this much
// memory enough for the system and for what Java uses outside the heap. 0 means
// unknown, for the total and for the result.
func Limit(total int) int {
	if total <= 0 {
		return 0
	}
	const reserve, reserveShare, smallShare = 3072, 4, 2
	// A small computer gives half, or nothing would be left for the game.
	limit := max(total-max(reserve, total/reserveShare), total/smallShare)
	return max(step, limit-limit%step)
}

func toMiB(bytes int64) int { return int((bytes + mib - 1) / mib) }

func roundUp(n int) int { return (n + step - 1) / step * step }
