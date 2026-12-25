# MCP server

AI programs that speak [MCP](https://modelcontextprotocol.io) (Claude Code, Claude Desktop and others) can use
mormiCommander while it runs: see and change what the panels show, select and find files, run commands, change options,
ask for the version and check for updates. They act in the window you have open, so you see everything they do.

The server is **on by default** and reachable from this computer and the local network, always with a key.
Options > AI turns it off and sets its port (47600). Configuration > AI settings shows it too.

## Connect a program

**From any computer on the local network:** Configuration > AI settings shows the command for Claude Code, address and key
included, with a Copy button:

```
claude mcp add --transport http mormicommander http://192.168.1.20:47600/mcp --header "Authorization: Bearer <key>"
```

Other programs need the same two things: the address (streamable HTTP) and the `Authorization` header.

**On the same computer**, a program can start mormiCommander's bridge instead. It opens no window and needs no key,
because it reads it from your settings folder; it also works when mormiCommander is started later or uses another port:

```
claude mcp add mormicommander -- /Applications/mormicommander.app/Contents/MacOS/mormicommander --mcp
```

On Windows and Linux the command is the path of the `mormicommander` program with `--mcp`. As a JSON configuration:

```json
{"mcpServers": {"mormicommander": {"command": "/Applications/mormicommander.app/Contents/MacOS/mormicommander", "args": ["--mcp"]}}}
```

## Tools

| Tools | What they do |
| --- | --- |
| `get_version` | version, platform, whether the app is running |
| `check_for_updates` | asks GitHub for the latest release; it never installs one |
| `get_state` | what both panels show: folder, cursor, numbers of files, selection |
| `set_panel_path`, `set_panel_paths`, `open_folder` | go to a folder in a panel |
| `select_files`, `find_files` | select by mask or name; search |
| `list_commands`, `run_command` | run commands (`cm_…`): switch and swap panels, tabs, views, sorting, selection, compare |
| `list_settings`, `get_setting`, `set_setting` | read and change options about looks, sorting, quick search, tabs and the viewer |
| `get_colors`, `set_colors`, `restore_colors` | the colours |
| `pack_files` | packs copies of files into a new archive; never touches an existing one |

They are the tools of the built-in AI search, with the same limits: nothing deletes, moves, renames or overwrites files,
runs programs or a shell, or changes options about programs, paths, confirmations, the network or the AI (this server
included). What is allowed is a reviewed list, [`aitools-allow.js`](../frontend/src/features/aitools-allow.js).

## Safety

- Every request needs the key. It is made at random once and kept in `mcp/token` in the settings folder, readable by you
  only. **New key** in AI settings replaces it and locks out every program that has the old one.
- Whoever has the key can see file and folder names on this computer and use the tools above.
- The connection is plain HTTP, not encrypted: on a network you do not trust, someone could read the key. Turn the
  server off there.
- Only this computer and private addresses (192.168.x.x, 10.x.x.x, 172.16–31.x.x, 169.254.x.x) are answered, and never a
  web page. The system's firewall may ask once whether mormiCommander may accept connections.
- When the port is taken (a second copy of the app), a free one is used; AI settings shows the real one.
- A demo run (`--demo`) starts no server.
