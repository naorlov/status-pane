# Records demo.gif: vhs demo/demo.tape, from the repo root.
Output demo/demo.gif
Set Shell "bash"
Set FontSize 18
Set Width 820
Set Height 560
Set Padding 16
Set Theme "Catppuccin Mocha"
Hide
Type "rm -rf ~/.local/state/pitwall/demo.*; (demo/driver.sh &) ; clear; PATH=demo/fake-clipboard:$PATH build/pitwall demo" Enter
Sleep 1s
Show
Sleep 7s
Type@60ms "@"
Sleep 1.5s
Type@60ms "3, and check logout too: "
Ctrl+V
Sleep 1s
Enter
Sleep 12s
Hide
Ctrl+C
Type "rm -rf ~/.local/state/pitwall/demo.*" Enter
