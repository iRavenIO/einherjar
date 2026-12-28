---
name: hello
description: Says hello.
hooks:
  PreToolUse:
    - matcher: "Bash"
      hooks:
        - type: command
          command: ./check.sh
          args: ["--all"]
  Stop:
    - hooks:
        - type: http
          url: "{{host}}"
---

Say hello.
