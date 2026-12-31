# vesta

A command-line tool for sending formatted messages to [Vestaboard](https://www.vestaboard.com/) Note and Flagship devices.

Features auto-wrapping, centering, color/symbol escape codes, and a dry-run preview mode.

## Setup

### Prerequisites

- Go 1.22+
- A Vestaboard with a Read/Write API key (cloud) or a Local API key (local)

### Obtaining API Tokens

#### Cloud API Token (Read/Write Key)

1. Go to the [Vestaboard web app](https://web.vestaboard.com/)
2. Sign in with your Vestaboard account
3. Select your board and go to **Settings**
4. Navigate to **Integrations** > **Vestaboard API**
5. Click **Enable** to generate a Read/Write API key
6. Copy the key and store it securely

#### Local API Token

The local API allows direct communication with your board over your local network. To obtain a local API token:

1. **Get your Enablement Token:**
   - Open the Vestaboard app on your phone
   - Go to your board's **Settings** > **Local API**
   - Enable the Local API and copy the **Enablement Token**
   - Note your board's **IP address** shown in the app

2. **Exchange the Enablement Token for a Local API Key:**

   ```sh
   curl -X POST "http://YOUR_BOARD_IP:7000/local-api/enablement" \
     -H "X-Vestaboard-Local-Api-Enablement-Token: YOUR_ENABLEMENT_TOKEN"
   ```

   Example:
   ```sh
   curl -X POST "http://192.168.1.100:7000/local-api/enablement" \
     -H "X-Vestaboard-Local-Api-Enablement-Token: abc123-def456-ghi789"
   ```

   The response contains your Local API Key:
   ```json
   {"apiKey":"your-local-api-key-here"}
   ```

3. **Store the Local API Key** - this is the token you'll use with vesta. The enablement token is single-use and can be discarded.

### Install

```sh
# Clone, build and install to ~/.local/bin
git clone https://github.com/jefflaplante/vesta.git
cd vesta
make install

# Somewhere else
make install PREFIX=/usr/local      # /usr/local/bin/vesta
make install BINDIR=/opt/bin        # /opt/bin/vesta

# Or with the Go toolchain alone, to $GOBIN (~/go/bin)
go install github.com/jefflaplante/vesta@latest
```

`make install` used to run `go install`, which put the binary in
`~/go/bin`. If one is still there and comes first on your `PATH`, remove
it: `rm ~/go/bin/vesta`. `make uninstall` removes the installed binary and
leaves the config and state alone.

### Configure

Set your API token securely (hidden input, avoids shell history):

```sh
vesta config set token
```

Or provide it directly:

```sh
vesta config set token YOUR_API_KEY
```

Or use an environment variable:

```sh
export VESTABOARD_API_KEY=YOUR_API_KEY
```

Set your device type (defaults to `note`):

```sh
vesta config set device flagship
```

Verify your configuration:

```sh
vesta config show
```

### Local API Setup (Optional)

The local API allows direct communication with your Vestaboard over your local network, bypassing the cloud. This provides lower latency and works without internet connectivity.

1. Obtain your Local API key (see [Obtaining API Tokens](#obtaining-api-tokens) above)
2. Configure the local URL and token:

```sh
vesta config set local-url 192.168.1.100:7000  # Your board's IP
vesta config set local-token                    # Prompts for token
```

3. Use local mode:

```sh
# Per-command with --local flag
vesta send --local "Hello"
vesta read --local

# Or set as default
vesta config set api-mode local
vesta send "Hello"  # Now uses local API by default
```

Environment variables are also supported:

```sh
export VESTABOARD_LOCAL_URL=192.168.1.100:7000
export VESTABOARD_LOCAL_API_KEY=YOUR_LOCAL_KEY
export VESTABOARD_API_MODE=local
```

## Usage

### Send a message

```sh
vesta send "Hello World"
```

Messages auto-wrap to fit the board. Use `\n` for explicit line breaks:

```sh
vesta send "Line one\nLine two"
```

### Center a message

```sh
vesta send -c "Centered"
```

### Preview without sending

```sh
vesta send --dry-run "Testing 123"
```

```
It fits. 11 of 45 flaps.
TESTING 123
```

`vesta preview "Testing 123"` is the same thing.

### Read from stdin (scripting)

```sh
echo "Hello" | vesta send -
cat message.txt | vesta send -c -
```

### Read the board

```sh
vesta read
```

### Escape codes

Use escape codes in your message for colors and symbols:

| Code | Description |
|------|-------------|
| `{red}` | Red tile |
| `{orange}` | Orange tile |
| `{yellow}` | Yellow tile |
| `{green}` | Green tile |
| `{blue}` | Blue tile |
| `{violet}` | Violet tile |
| `{white}` | White tile |
| `{black}` | Black tile |
| `{filled}` | Filled tile |
| `{deg}` | Degree symbol (Flagship only) |
| `{<3}` or `<3` | Heart (Note only) |
| `{0}`-`{71}` | Raw character code |

```sh
vesta send "{red}{orange}{yellow}{green}{blue}{violet} Rainbow"
vesta send "I <3 Go"
```

### Global flags

| Flag | Description |
|------|-------------|
| `--device note\|flagship` | Override device type for this command |
| `-l`, `--local` | Use local API instead of cloud |
| `-v`, `--verbose` | Show detailed error information |

## The board's memory

vesta remembers what the board shows, what it goes back to, and who may
replace it. Every command below is also a tool of the Conduit plugin, with
the same arguments.

```sh
vesta show                                   # what is up, by whom, until when, what is next
vesta send "DINNER AT 7" --dwell-minutes 30  # then back to what was there
vesta hold --on --minutes 60                 # nothing replaces it for an hour
vesta hold --on --until 07:00                # or until the clock next shows 7:00
vesta hold --on=false
vesta clear

vesta schedule_add "GOOD MORNING" --at 07:00 --repeat daily --dwell-minutes 60
vesta schedule_list
vesta schedule_skip <id>                     # the next run only
vesta schedule_remove <id>

vesta saved_add "BACK SOON" --align center
vesta show_now <id>                          # a scheduled, saved or history message, now
vesta history

vesta settings_set jules.per_hour 2          # the assistant's limits: see below
vesta settings_set quiet 22:00-07:00
vesta tick                                   # the clock; a timer runs it once a minute
```

Who may change the board:

1. The owner (the command line, a tap in a client, or the assistant in a
   conversation the owner is in) always can.
2. A hold keeps the board as it is. A scheduled message due during a hold
   waits (or is skipped, `--if-held skip`), and is shown when the hold ends
   only if it is still current. Every hold ends by itself: after `--minutes`
   (default 240, at most 1440) or at `--until`.
3. A scheduled message replaces anything but a held board.
4. The assistant's own posts (`post`, with a `--kind`) come last: the owner
   can switch them or a kind off, limit them per hour and set quiet hours. A
   refused post is written to the history with the reason.

State is a few JSON files in `~/.local/share/vesta` (`VESTA_DIR`, or `dir`
in the config). `timezone` in the config (an IANA name) is the zone of the
schedule and the quiet hours; the default is the machine's.

### Which config and state a run uses

`vesta paths` (add `--json` for a script) shows the config file and state
directory a run would use and what chose each (`VESTA_CONFIG`, `VESTA_DIR`,
`dir` in the config, or the default), the state files, the API mode,
whether each token is set and from where (never its value), and any second
state directory it finds on the machine, with a warning when there is one.
It reads only, and it still answers when the config does not load or the
board is not set up. The Conduit plugin answers the same question for
itself, so the two can be compared:

```bash
vesta paths                         # what a command typed here would use
conduit plugins call vesta paths    # what the plugin uses
```

### JSON output

`--json` prints a command's result as JSON: every tool command, and `read`,
`config show` (tokens masked) and `version`. A command that prints no result
(`config set`, `transition`) refuses the flag.

```sh
vesta read --json            # {"device": "note", "cells": [[...], ...]}
vesta read --json --decode   # {"device": "note", "rows": ["HELLO <3", "", ""], "text": "HELLO <3"}
```

`--decode` gives each row as text with vesta's own escape codes (`{red}`,
`<3`, `{deg}`, `{N}` for a code with no character), so a row can be given
back to `send`. `text` is the rows joined with line breaks.

### A board that is not there

`VESTABOARD_API_MODE=fake` (or `api_mode: fake`) sends to a file,
`fake-board.json` in the state directory, instead of a board. Use it to try
the commands, in tests, and in a Conduit sandbox.

## Conduit plugin

vesta is a [Conduit](https://github.com/jefflaplante/conduit) plugin
(protocol 1): the tools above for the assistant, and five home tiles.

```json
"plugins": {
  "entries": {
    "vesta": {
      "path": "/usr/local/bin/vesta",
      "tiles": ["board", "compose", "next", "jules", "history"],
      "page": "Board"
    }
  }
}
```

```sh
vesta conduit manifest
echo '{"protocol":1,"args":{"text":"HELLO"},"context":{"origin":"cli"}}' | vesta conduit call preview
vesta conduit view board
```

The protocol is served by
[aegis-plugin-sdk](https://github.com/jefflaplante/aegis-plugin-sdk): its
`Main` answers the three verbs, decodes the arguments strictly, checks the
call's origin against each tool's list, and adds the `paths` tool. The
tools and the command line come from one table (`internal/plugin/tools.go`):
each tool is also a command, with its arguments as flags.

The call's context decides whose call it is. A tap and the command line are
the owner, and a request with no context is the command line. A model turn
is the owner only when the gateway says a person is in it
(`"interactive": true`); otherwise `send` is treated as `post` with kind
alert and the owner-only tools are refused. A device is read as such a turn.
`settings_set` works from a tap or the command line only, so the assistant
cannot change its own limits, and the timer may run only `tick` (and
`paths`). An origin the protocol does not know is refused.

A refusal, and a board that does not take a message, is `{"ok": false}`
with exit status 0. A fault on this machine (a state file that cannot be
read or written) is a protocol failure: exit status 1, the reason on
stderr. One vesta at a time changes the state; another waits up to 10
seconds, then answers that vesta is busy.

### The rest of the household

There is one board, so household members share your vesta: in Conduit's
entry, `"members": "shared"` with the tools you choose for them.

```json
"members": "shared", "member_tools": ["show", "preview"],
"household_views": ["board"], "env": {"VESTA_OWNER_NAME": "Jo"}
```

`show` and `preview` read the board. Members can post only if you add
`send` to the list. A member's message:

- carries their name in `show`, on the board tile and in the history;
- goes up only when they ask for it in a chat, and stays at most an hour;
- waits when you hold the board, and is refused in the quiet hours;
- counts against a limit for each person: 3 an hour, or
  `vesta settings_set members.per_hour N` (0 stops them all).

Everything else is refused to a member, whatever the list says: clear,
hold, the schedule, saved messages, the draft and the settings. If you add
`history` or `schedule_list`, they read all of it. `VESTA_OWNER_NAME` (or
`owner_name` in the config) names you on a shared tile, which otherwise says
"You" to everybody.

### Wrap vectors

`internal/api.LayOut` is the one place text becomes flaps. Clients that draw
the board while the owner types port it and test the port against
`testdata/wrap_vectors.json` (text, align, device → cells, used, lines,
fits). After a deliberate change to the wrap:

```sh
go test ./internal/api -run TestWrapVectors -update-wrap-vectors
```

and copy the file to the clients that carry one.

## Device types

| Device | Rows | Columns |
|--------|------|---------|
| Note | 3 | 15 |
| Flagship | 6 | 22 |

### Version information

```sh
vesta version
```

## Development

```sh
make test       # Run tests
make test-v     # Run tests with verbose output
make lint       # Format and vet
make clean      # Remove binary
make all        # Clean, build, and test
```

## License

MIT
