# Records demo.gif: vhs demo/demo.tape, from the repo root.
Output demo/demo.gif
Set Shell "bash"
Set FontSize 18
Set Width 820
Set Height 560
Set Padding 16
Set Theme "Catppuccin Mocha"
Hide
Type "rm -f ~/.claude/status/demo.*; (demo/driver.sh &) ; clear; bin/claude-status demo" Enter
Sleep 1s
Show
Sleep 7s
Type@60ms "also check the logout redirect"
Sleep 600ms
Enter
Sleep 12s
Hide
Ctrl+C
Type "rm -f ~/.claude/status/demo.*" Enter
