package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/rigerc/packdex/internal/crash"
	"github.com/rigerc/packdex/internal/game"
	"github.com/rigerc/packdex/internal/install"
	"github.com/rigerc/packdex/internal/model"
)

// stopGameGrace is how long a game gets to close when StopGame asks it to,
// the same grace as play and run server.
const stopGameGrace = 10 * time.Second

// GameStatusResult is what the game of a pack is doing and what it left
// behind. It is safe to show before the game was ever played.
type GameStatusResult struct {
	// Dir is the game folder of the pack.
	Dir string `json:"dir"`
	// Running is true while packdex's own game runs in Dir.
	Running bool `json:"running"`
	// PID and Started identify the running game.
	PID     int       `json:"pid,omitempty"`
	Started time.Time `json:"started,omitempty"`
	// Log is where the game writes its output.
	Log string `json:"log"`
	// CrashReport is the absolute path of the newest crash report, if any.
	CrashReport string `json:"crash_report,omitempty"`
	// Reasons are what the newest crash report blames.
	Reasons []string `json:"reasons,omitempty"`
}

// GameStatus reports the game of the pack around workDir: whether packdex's own
// game runs there, its process and log, and the reasons of the newest crash
// report if there is one.
func (d *Deps) GameStatus(workDir string) (GameStatusResult, error) {
	res := GameStatusResult{
		Dir: "", Running: false, PID: 0, Started: time.Time{}, Log: "", CrashReport: "", Reasons: nil,
	}
	dir, err := d.gameTarget(workDir)
	if err != nil {
		return res, err
	}
	res.Dir = dir
	res.Log = game.LogPath(dir)
	status, err := game.StatusOf(dir)
	if err != nil {
		return res, err
	}
	if status.Running {
		res.Running, res.PID, res.Started = true, status.PID, status.Started
		if status.Log != "" {
			res.Log = status.Log
		}
	}
	if report := crash.Newest(dir, nil); report != "" {
		res.CrashReport = filepath.Join(dir, filepath.FromSlash(report))
		res.Reasons = crash.Reasons(crash.Read(dir, report))
	}
	return res, nil
}

// StopGame stops packdex's own game of the pack around workDir with the grace
// that play uses, and reports whether a game was running. A game that is not
// running, or a pack that was never played, is false and no error. When ctx is
// already done nothing is stopped and ctx.Err() is returned.
func (d *Deps) StopGame(ctx context.Context, workDir string) (bool, error) {
	dir, err := d.gameTarget(workDir)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	status, err := game.StatusOf(dir)
	if err != nil {
		return false, err
	}
	if !status.Running {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := game.StopRunning(dir, stopGameGrace); err != nil {
		return false, err
	}
	return true, nil
}

// gameTarget is the game folder of the pack around workDir, chosen as play's
// own launcher chooses it.
func (d *Deps) gameTarget(workDir string) (string, error) {
	packDir, err := d.findPack(workDir)
	if err != nil {
		return "", err
	}
	if _, err := OpenPack(packDir); err != nil {
		return "", err
	}
	local, err := install.ReadLocal(packDir)
	if err != nil {
		return "", err
	}
	target, err := install.SelectTarget(install.TargetQuery{
		Side: model.SideClient, To: "", PackDir: packDir, Local: local, WorkDir: workDir, Resolver: nil,
	})
	if err != nil {
		return "", err
	}
	return target.Dir, nil
}
