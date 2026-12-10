package conversations

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func startConversationProcess(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	if cmd.Err != nil {
		return nil, cmd.Start()
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	if err := wrapConversationBatch(cmd); err != nil {
		return rejectConversationStart(cmd, err)
	}
	tree, err := ownedprocess.Start(ctx, cmd)
	if err != nil {
		return nil, err
	}
	return tree.Stop, nil
}

func rejectConversationStart(cmd *exec.Cmd, err error) (func() error, error) {
	// A refused Start closes the child ends of the pipes allocated by exec.
	cmd.Err = err
	return nil, cmd.Start()
}

func wrapConversationBatch(cmd *exec.Cmd) error {
	switch strings.ToLower(filepath.Ext(cmd.Path)) {
	case ".cmd", ".bat":
	default:
		return nil
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return fmt.Errorf("find Windows command interpreter: %w", err)
	}
	shim := cmd.Path
	if !filepath.IsAbs(shim) && cmd.Dir != "" {
		shim = filepath.Join(cmd.Dir, shim)
	}
	if strings.ContainsAny(shim, "\"\r\n") {
		return fmt.Errorf("invalid conversation launcher path %q", shim)
	}
	// Pass the path as data. A percent sign in a directory name must
	// survive cmd.exe's expansion, and delayed expansion is disabled.
	const shimEnv = "AGNOSTIC_AI_CONVERSATION_SHIM"
	args := []string{`"%` + shimEnv + `%"`}
	for _, arg := range cmd.Args[1:] {
		if strings.ContainsAny(arg, "\"%\r\n") {
			return fmt.Errorf("invalid argument for conversation launcher %s", shim)
		}
		args = append(args, `"`+arg+`"`)
	}
	cmd.Env = append(cmd.Environ(), shimEnv+"="+shim)
	cmd.Path = filepath.Join(system, "cmd.exe")
	cmd.SysProcAttr.CmdLine = syscall.EscapeArg(cmd.Path) + ` /d /s /v:off /c "` + strings.Join(args, " ") + `"`
	return nil
}
