package config

import (
	"fmt"
	"slices"
)

// InboxModeKey is the config.json member that says when the Claude Code hooks show a session its inbox.
const InboxModeKey = "inboxMode"

// InboxMode is when the hooks show a session what its team changed in the plan repo. It is saved only in the
// global config: no file of a repository can set it, so nobody switches it on for a teammate.
type InboxMode string

// The inbox modes. internal/hooks/inboxhook says what each one does.
const (
	InboxOff          InboxMode = "off"
	InboxSessionStart InboxMode = "session-start"
	InboxDeltas       InboxMode = "deltas"
	InboxCheckpoints  InboxMode = "checkpoints"
)

// InboxModes lists the modes in display order.
var InboxModes = []InboxMode{InboxDeltas, InboxSessionStart, InboxCheckpoints, InboxOff}

// OrDefault is m, or the default mode when the user chose none.
func (m InboxMode) OrDefault() InboxMode {
	if m == "" {
		return InboxDeltas
	}
	return m
}

// Check reports why m cannot be saved, or nil.
func (m InboxMode) Check() error {
	if !slices.Contains(InboxModes, m) {
		return fmt.Errorf("%s: unknown mode %q (want deltas, session-start, checkpoints or off)", InboxModeKey, string(m))
	}
	return nil
}

func parseInboxMode(v value) (InboxMode, error) {
	if !v.isString() {
		return "", fmt.Errorf("%s: must be a string", InboxModeKey)
	}
	m := InboxMode(v.str)
	if err := m.Check(); err != nil {
		return "", err
	}
	return m, nil
}

// SaveInboxMode saves m in the config at path, as SaveChannel does for the channel.
func SaveInboxMode(path string, m InboxMode) error {
	if err := m.Check(); err != nil {
		return err
	}
	return saveMember(path, InboxModeKey, outString(string(m)), func(v value) bool {
		saved, err := parseInboxMode(v)
		return err == nil && saved == m
	})
}
