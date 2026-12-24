# In the browser

```
pcn ui
```

opens your network in the browser: what runs where and for how long, what waits and why, logs as they are
written, the history, statistics, and how fast each device is. A click on a device shows its load and
temperature over time, what slows jobs on it and what they may use. You can cancel jobs, put a waiting one on
a device of your choice, pause and wake devices, let one compute on until a time, and add or remove them. It works on Linux, macOS and Windows and needs nothing besides `pcn`.
The pages follow the language of the browser (English or German) and its light or dark mode.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/ui-dark.png">
  <img src="images/ui-light.png" alt="The page Now: what each device computes and when it will be done, what waits and why, and the jobs of the day">
</picture>

The pages stay open until you press Ctrl+C in the terminal. `--port` sets a fixed port, `--no-browser`
only prints the address.

## Without a second computer

```
pcn demo
```

shows the same pages with a network that is made up: four devices, three projects and a month of jobs.
The devices only pretend to work. Nothing leaves the computer, and nothing stays after Ctrl+C.

## On another computer over SSH

`pcn ui` in an SSH session prints the address instead of opening it, together with the command that makes
the port reachable from the computer in front of you:

```
ssh -L 41873:127.0.0.1:41873 server
```

## Who can see the pages

Only you, on this computer:

- The server listens on 127.0.0.1 and refuses requests that name another host or come from another page.
- The address contains a key that works once. The page trades it for a token that it keeps for this tab.
  Another user of the computer gets nothing for the key, even one who reads it from the list of
  processes before the browser has started. Enter in the terminal opens a new address.
- Everything is part of `pcn`. The pages load nothing from the internet, and the browser is told to
  refuse it.
- The hub decides what is allowed, as it does for every other command: `pcn ui` uses the certificate of
  this computer. Adding and removing devices needs the role `admin` ([setup](setup.md#2-adding-devices)).
