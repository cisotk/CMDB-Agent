# CISOTK CMDB agent

Keeps your list of computers up to date in [CISOTK](https://ciso-toolkit.com). It tells the CMDB what a Linux, Windows or macOS computer is: its name, its system, its hardware and its programs.

It runs for a few seconds every hour, then stops. Nothing stays in memory.

It is made to be read: a few Go files, no outside libraries. Start with [`facts.go`](facts.go), which lists everything that can be sent.

## What it can't do

- **It takes no orders.** CISOTK can't send it a command, a file, a path or an update. Its only possible answers are in [`client.go`](client.go): "here is your token" and "send everything again".
- **It opens no port.** Every connection goes out, over HTTPS.
- **It changes nothing.** The only file it writes is its own state: a token and two dates.
- **It isn't an administrator.** It runs as a user with no login and almost no rights.

## See it before you trust it

This prints exactly what would be sent, and sends nothing:

```sh
go run . --show
```

## What it reads

| Sent | Linux | Windows | macOS |
| --- | --- | --- | --- |
| Name, system and version | `/proc`, `/etc/os-release` | registry | `sw_vers` |
| Maker, model, serial number | `/sys/class/dmi` | registry, SMBIOS table | `system_profiler` |
| Laptop, desktop, server or virtual | same | same | same |
| Processor, memory, size of the main disk | `/proc` | system calls | `sysctl`, system calls |
| Is the main disk encrypted? | LUKS, in `/sys/dev/block` | not read: it would need an administrator | `fdesetup status` |
| Addresses of the network cards | the system | the system | the system |
| Real network cards: name, speed, plugged in or not | `/sys/class/net` | system call | `system_profiler`, without the speed |
| Disks inside the computer: model, size, kind | `/sys/block` | system calls | `system_profiler` |
| Servers only: height in a rack | SMBIOS table | SMBIOS table | no |
| Servers only: the network card of their router | `/proc/net` | system calls | no |
| Installed programs and versions | dpkg, apk or `rpm -qa` | registry | `system_profiler`, only `/Applications` |
| Owner and tags | only what you wrote in the settings | same | same |

**It never reads or sends** user names, passwords, files, documents, browsing, log files, running programs, command lines or location. It never looks at what people do.

The router is only sent for servers, so that CISOTK can draw what each one stands on. For somebody's laptop or desktop it is left out: the router of a home would say where that home is.

It doesn't scan the network. To map who talks to whom, use the [Atlas agent](https://github.com/cisotk/Atlas-Agent). A server can have both: the CMDB sees that they speak of the same machine.

## Install

In CISOTK, open **Infrastructure Security, CMDB, Set-up** and copy the command. The same key works for many computers until it expires. Each computer then gets a token of its own, and the key is no longer used.

### Linux and macOS

```sh
git clone https://github.com/cisotk/CMDB-Agent.git
cd CMDB-Agent
sudo ./packaging/install.sh --api https://api.example.com --key cmk_...
```

The script uses Go to build this source if it is installed. If not, it downloads the latest release and checks its checksum. Linux needs systemd.

### Windows

In PowerShell, as administrator:

```powershell
git clone https://github.com/cisotk/CMDB-Agent.git
cd CMDB-Agent
powershell -ExecutionPolicy Bypass -File .\packaging\install.ps1 -Api https://api.example.com -Key cmk_...
```

It downloads the latest release and checks its checksum. Without Git, download this repository as a ZIP file first. It needs Windows 10, Windows Server 2016 or newer.

To use your own build, put `cmdb-agent.exe` in the main folder: `GOOS=windows go build -o cmdb-agent.exe .`

### Many computers

The installers ask nothing, so Intune, Jamf, Group Policy, Ansible or a golden image can run them. In an image, install the agent on the first start and not before: otherwise every copy has the same token.

### Options

| Linux, macOS | Windows | |
| --- | --- | --- |
| `--owner ana@example.com` | `-Owner` | who uses this computer, or answers for it |
| `--tags "paris, finance"` | `-Tags` | your own words |
| `--off "software"` | `-Off` | never sent: `software`, `addresses` (with the router), `serial` |
| `--remove` | `-Remove` | remove the agent and its files |

## Settings

`/etc/cisotk-cmdb/agent.conf`, or `C:\ProgramData\CISOTK CMDB\agent.conf` on Windows:

```
api = https://api.example.com
key = cmk_...
owner = ana@example.com
tags = paris, finance
off = software
```

Changes count from the next report. An owner you write in CISOTK wins over the one in this file.

On Linux only root can read the serial number. The installer writes it in this file as `serial = ...`, so that the agent doesn't need to be root. Use `--off serial` if you don't want to send it. The same goes for `height = 2`, the height of a server in a rack.

**Behind a proxy:** on Linux, see the comment in [`cisotk-cmdb.service`](packaging/cisotk-cmdb.service). On Windows, set the system variable `HTTPS_PROXY`. On macOS, add it to [`com.cisotk.cmdb.plist`](packaging/com.cisotk.cmdb.plist) as `EnvironmentVariables`.

## Check, pause, remove

| | Linux | Windows | macOS |
| --- | --- | --- | --- |
| Report now | `sudo systemctl start cisotk-cmdb` | `Start-ScheduledTask 'CISOTK CMDB agent'` | `sudo launchctl kickstart system/com.cisotk.cmdb` |
| What it says | `journalctl -u cisotk-cmdb` | `Get-ScheduledTaskInfo 'CISOTK CMDB agent'` | `cat /var/db/cisotk-cmdb/agent.log` |
| Pause | `sudo systemctl stop cisotk-cmdb.timer` | `Disable-ScheduledTask 'CISOTK CMDB agent'` | `sudo launchctl disable system/com.cisotk.cmdb` |

To remove it, run the installer with `--remove` or `-Remove`. If you remove the computer's agent in CISOTK, it says so once and stays quiet from then on.

## What is sent when nothing changes

One short message: "nothing changed". The facts are sent when something is different, and once a day. Start times differ by up to ten minutes, so a large company doesn't call at the same second.

CISOTK encrypts what it receives with a key of your own account.

## Without systemd

Build it with `CGO_ENABLED=0 go build`, write the settings file, and have cron run `cmdb-agent --config FILE --state FOLDER` every hour, as a normal user.

## Check a release

Each release is built by GitHub from this source and signed:

```sh
gh attestation verify cmdb-agent-linux-amd64.tar.gz --repo cisotk/CMDB-Agent
```

## The code

| File | |
| --- | --- |
| `facts.go` | Everything that can be sent |
| `client.go` | The two calls to CISOTK, and its possible answers |
| `config.go` | The settings file |
| `unixread.go`, `read_linux.go` | Reading Linux |
| `read_windows.go`, `wintables.go`, `winname.go`, `smbios.go` | Reading Windows |
| `read_darwin.go`, `mac.go` | Reading macOS |
| `main.go` | The start |
| `packaging/` | Installers, and `build.sh`, which makes the release files |

Tests: `go test ./...`. Go 1.26 or newer. To publish a version, push a tag such as `v1.0.0`.

Found a security problem? Please see [SECURITY.md](SECURITY.md).
