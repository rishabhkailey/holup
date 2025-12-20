package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"regexp"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/Masterminds/sprig/v3"
	"github.com/mattn/go-shellwords"
	"gopkg.in/yaml.v2"
)

type rule struct {
	Pattern string            `yaml:"pattern"`
	Message string            `yaml:"message"`
	vars    map[string]string // named capture groups from regex + default variables like INPUT_CMD
}

type config struct {
	GlobalVarsNamedGroups []string `yaml:"global_vars_named_groups"`
	Rules                 []rule   `yaml:"rules"`
}

func main() {
	inputCmd := getinputCmd()
	go exitOnSignal()
	cfg, err := getConfig()
	if err != nil {
		panic("failed to load config: " + err.Error())
	}

	rule := getMatchingRule(inputCmd, cfg.Rules)
	if rule != nil {
		message, err := renderMessage(*rule)
		if err != nil {
			fmt.Printf("failed to render message: %v", err)
			os.Exit(1)
		}
		input, err := getUserConfirmation(message)
		if err != nil {
			fmt.Printf("encountered error, aborting the execution: %v", err)
			os.Exit(1)
		}
		if !input {
			fmt.Printf("aborting...")
			os.Exit(0)
		}
	}

	debugLog("executing command: %s", strings.Join(inputCmd, " "))
	if len(inputCmd) > 1 {
		output, err := runCommand(inputCmd, true)
		if err != nil {
			fmt.Fprint(os.Stderr, output)
			fmt.Println(err)
			os.Exit(1)
		}

		fmt.Println(output)
	}
}

func getinputCmd() []string {
	return os.Args[1:]
}

func exitOnSignal() {
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc,
		syscall.SIGHUP,
		syscall.SIGINT,
		syscall.SIGTERM,
		syscall.SIGQUIT)
	s := <-sigc
	fmt.Printf("%v signal received, aborting", s)
	os.Exit(1)
}

func getUserConfirmation(message string) (input bool, err error) {
	message += "\n[y/n]: "
	fmt.Print(message)

	for {
		var input string
		_, err := fmt.Scanln(&input)
		if err != nil {
			return false, fmt.Errorf("failed to read user input: %w", err)
		}

		if strings.HasPrefix(input, "y") || strings.HasPrefix(input, "Y") {
			return true, nil
		}

		if strings.HasPrefix(input, "n") || strings.HasPrefix(input, "N") {
			return false, nil
		}

	}
}

func templateExecFn(cmd string) string {
	cmdParts, err := shellwords.Parse(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to parse command '%s': %v\n", cmd, err)
		return "<error>"
	}

	output, err := runCommand(cmdParts, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to run command '%s': %v: %v\n", cmd, err, output)
		return "<error>"
	}
	return strings.Trim(output, "\n")
}

func renderMessage(rule rule) (string, error) {
	if rule.Message == "" {
		return "", nil
	}
	messageTemplate, err := template.New("message").
		Funcs(sprig.FuncMap()). // spig functions
		Funcs(template.FuncMap{ //custom functions
			"exec": templateExecFn,
		},
		).
		Parse(rule.Message)
	if err != nil {
		return "", fmt.Errorf("failed to parse message template: %w", err)
	}
	debugLog("rendering message template: %s with vars: %v", rule.Message, rule.vars)
	var renderedMessage strings.Builder
	err = messageTemplate.Execute(&renderedMessage, rule.vars)
	if err != nil {
		return "", fmt.Errorf("failed to execute message template: %w", err)
	}

	return renderedMessage.String(), nil
}

var debugLogEnabled = os.Getenv("HOLUP_DEBUG") == "true"

func debugLog(format string, a ...interface{}) {
	if debugLogEnabled {
		fmt.Printf("[DEBUG] "+format+"\n", a...)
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

// returns the first matching rule, or nil if no rule matches
func getMatchingRule(cmdArgs []string, rules []rule) *rule {
	command := strings.Join(cmdArgs, " ")
	for i := range rules {
		rule := &rules[i]
		if rule.Pattern != "" {
			regexp, err := regexp.Compile(rule.Pattern)
			if err != nil {
				fmt.Printf("[WARN] holup failed to compile regex \"%s\": %v", rule.Pattern, err)
				continue
			}

			if regexp.MatchString(command) {
				match := regexp.FindStringSubmatch(command)
				for i, name := range regexp.SubexpNames() {
					if i != 0 && name != "" {
						rule.vars[name] = match[i]
					}
				}
				return rule
			}
		}
	}
	return nil
}

func getConfig() (config, error) {
	configFile := os.Getenv("HOLUP_CONFIG")
	if configFile == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			debugLog("failed to get user home dir: %v", err)
			homeDir = ""
		}
		configFile = path.Join(homeDir, ".holup", "config.yaml")
		configFile = os.ExpandEnv(configFile)
	}

	var cfg config
	file, err := os.ReadFile(configFile)
	if err != nil {
		return cfg, err
	}

	err = yaml.Unmarshal(file, &cfg)
	if err != nil {
		return cfg, err
	}

	inputCmd := getinputCmd()
	var globalVars map[string]string = make(map[string]string)
	for _, r := range cfg.GlobalVarsNamedGroups {
		regexp, err := regexp.Compile(r)
		if err != nil {
			fmt.Printf("failed compiling global regexp: %v", err)
			continue
		}
		appendMap(globalVars, getNamedGroupValues(*regexp, strings.Join(inputCmd, " ")))
	}
	debugLog("global vars from regexp '%v': %v", cfg.GlobalVarsNamedGroups, globalVars)

	for i := range cfg.Rules {
		if cfg.Rules[i].vars == nil {
			cfg.Rules[i].vars = map[string]string{}
		}
		cfg.Rules[i].vars["INPUT_CMD"] = strings.Join(inputCmd, " ")
		if len(globalVars) > 0 {
			for k, v := range globalVars {
				cfg.Rules[i].vars[k] = v
			}
		}
	}

	return cfg, nil
}

func getNamedGroupValues(regexp regexp.Regexp, input string) map[string]string {
	var output = make(map[string]string)
	match := regexp.FindStringSubmatch(input)
	if match == nil {
		return output
	}
	for i, name := range regexp.SubexpNames() {
		if i != 0 && name != "" && i < len(match) {
			output[name] = match[i]
		}
	}
	return output
}

func appendMap(m1, m2 map[string]string) map[string]string {
	for k, v := range m2 {
		m1[k] = v
	}
	return m1
}
