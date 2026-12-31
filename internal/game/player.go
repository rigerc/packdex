package game

import (
	"crypto/md5" //nolint:gosec // the game derives offline UUIDs with MD5
	"encoding/hex"

	"github.com/rigerc/packdex/internal/model"
)

// Player is somebody without an account.
type Player struct{ Name, UUID string }

// OfflinePlayer is the player with this name. The UUID is the one the game
// derives itself for offline players, as 32 hex digits.
func OfflinePlayer(name string) (Player, error) {
	if err := model.CheckPlayerName(name); err != nil {
		return Player{Name: "", UUID: ""}, err
	}
	sum := md5.Sum([]byte("OfflinePlayer:" + name)) //nolint:gosec // see the import
	sum[6] = sum[6]&0x0f | 0x30                     // version 3
	sum[8] = sum[8]&0x3f | 0x80                     // the variant of RFC 4122
	return Player{Name: name, UUID: hex.EncodeToString(sum[:])}, nil
}
