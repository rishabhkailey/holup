# holup ✋

**holup** is a small CLI tool that helps stop mistakes when running risky commands, especially in production.

It runs **before** your command.  
If the command looks dangerous, it **pauses** and asks you to confirm.

## What it does

- Watches commands like `kubectl` and `kafkactl`
- **You define which commands are risky** using patterns
- Shows a warning before running the command

## How risky commands are defined

You must tell **holup** which commands are dangerous.  
This is done using a config file with patterns.

### Sample config

```yaml
global_vars_named_groups:
  - '((-n|--namespace)(=|\s+)(?P<NAMESPACE>[^\s]+))'
  - '((-c|--context)(=|\s+)(?P<CONTEXT>[^\s]+))'

rules:
  - pattern: 'kubectl\s+(delete|replace|edit|drain|patch|label|annotate|rollout\s+(restart|undo)|scale)'
    message: >
      [DANGER] Run "{{.INPUT_CMD}}" on cluster "{{default (exec "kubectl config current-context") .CONTEXT}}"
      in namespace "{{default (exec "kubectl config view --minify --output 'jsonpath={..namespace}'") .NAMESPACE}}"
      ?
```

### What this config does (simple)

- The **pattern** matches risky `kubectl` commands like:
  - delete
  - scale
  - rollout restart
- It reads:
  - namespace from `-n` or `--namespace`
  - cluster from `--context` or current kube config
- If the pattern matches, holup stops and shows a warning

## Example

### Command you type
```bash
k delete pod -n test abc
```

### What holup shows
```bash
[DANGER] Run "kubectl delete pod -n test abc" on cluster "prod-cluster" in namespace "test" ?

[y/n]:
```

You must press `y` to continue.  
If you press `n`, the command is stopped.

## How it works (simple)

- holup checks your command
- It compares the command with your defined patterns
- If a pattern matches:
  - It finds cluster and namespace
  - Shows a warning message
  - Waits for confirmation

## Installation

### 1. Build the tool

```bash
go build -o holup .
chmod +x holup
sudo mv holup /usr/local/bin/holup
```

### 2. Set aliases

This makes sure `kubectl` and `kafkactl` go through **holup**.

```bash
cat <<EOF | tee ~/holup.sh
alias kubectl="holup kubectl"
alias k="holup kubectl"
alias kafkactl="holup kafkactl"
EOF
```

Add it to your shell config:

```bash
echo "source ~/holup.sh" >> ~/.zshrc
# or
echo "source ~/holup.sh" >> ~/.bashrc
```

Reload your shell:

```bash
source ~/.zshrc
```

That’s it.  
Now risky commands will stop and ask before doing damage.
