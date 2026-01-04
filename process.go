package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var runningCommandsMap = make(map[*exec.Cmd]struct{})
var runningCommandsMapLock = sync.Mutex{}

func registerRunningCommand(c *exec.Cmd) {
	runningCommandsMapLock.Lock()
	defer runningCommandsMapLock.Unlock()
	debugLog("registering running command: %s", strings.Join(c.Args, " "))
	runningCommandsMap[c] = struct{}{}
}

func unregisterRunningCommand(c *exec.Cmd) {
	runningCommandsMapLock.Lock()
	defer runningCommandsMapLock.Unlock()
	debugLog("unregistering running command: %s", strings.Join(c.Args, " "))
	delete(runningCommandsMap, c)
}

func broadcastSignalToRunningCommands(sig os.Signal) {
	runningCommandsMapLock.Lock()
	defer runningCommandsMapLock.Unlock()
	for c := range runningCommandsMap {
		if c.Process == nil {
			continue
		}
		p := c.Process
		debugLog("sending signal %v to process %d", sig, p.Pid)
		err := p.Signal(sig)
		if err != nil {
			fmt.Printf("failed sending signal %v to process %d: %v\n", sig, p.Pid, err)
		}
	}
}

// directOutput: if true, command's stdout and stderr are directly connected to os.Stdout and os.Stderr. this is used to run the actual command
// if false, command's stdout and stderr are captured and returned, useful for the exec function used in the templates
func runCommand(cmdParts []string, directOutput bool) (output string, err error) {
	debugLog("running command: %s", strings.Join(cmdParts, " "))
	startTime := time.Now()
	defer func() {
		debugLog("command '%s' finished in %s", strings.Join(cmdParts, " "), time.Since(startTime))
	}()
	var cmd *exec.Cmd
	if len(cmdParts) == 1 {
		cmd = exec.Command(cmdParts[0])
	} else {
		cmd = exec.Command(cmdParts[0], cmdParts[1:]...)
	}
	cmd.Stdin = os.Stdin
	registerRunningCommand(cmd)
	defer unregisterRunningCommand(cmd)
	if directOutput {
		cmd.Stderr = os.Stderr
		cmd.Stdout = os.Stdout
		err = cmd.Run()
		return
	}
	stderrBuffer := bytes.NewBuffer(make([]byte, 0))
	cmd.Stderr = stderrBuffer
	stdoutBuffer := bytes.NewBuffer(make([]byte, 0))
	cmd.Stdout = stdoutBuffer

	err = cmd.Run()
	stderrBytes := stderrBuffer.Bytes()
	stdoutBytes := stdoutBuffer.Bytes()
	output = string(stdoutBytes)
	if err != nil {
		err = fmt.Errorf("%w: %s", err, string(stderrBytes))
		return
	}
	if cmd.ProcessState.ExitCode() > 0 {
		err = fmt.Errorf("exit code %d: %s", cmd.ProcessState.ExitCode(), string(stderrBytes))
		return
	}
	if len(stderrBytes) > 0 {
		debugLog("command '%s' produced stderr output: %s", strings.Join(cmdParts, " "), string(stderrBytes))
	}
	return
}
