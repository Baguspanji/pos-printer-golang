# POS Printer Middleware

A cross-platform HTTP middleware for printing to POS (Point of Sale) thermal printers. Supports Windows, macOS, and Linux.

## Features

- 🖨️ **Multi-Platform Support**: Works on Windows, macOS, and Linux
- 🔌 **Simple HTTP API**: Easy integration with any application
- 📝 **ESC/POS Compatible**: Supports standard ESC/POS commands
- 🚀 **Lightweight**: Single binary with no external dependencies (except CUPS on Unix-like systems)
- 💚 **Health Monitoring**: Built-in health check endpoint for monitoring and load balancers

## Platform Support

| Platform | Implementation | Requirements |
|----------|---------------|--------------|
| Windows  | Windows Spooler API | None (native) |
| macOS    | CUPS | Pre-installed on macOS |
| Linux    | CUPS | Usually pre-installed |

## Installation

### Download Pre-built Binaries

Download the appropriate binary for your platform:

- **Windows**: `pos-printer-windows.exe`
- **macOS (Intel)**: `pos-printer-darwin-amd64`
- **macOS (Apple Silicon)**: `pos-printer-darwin-arm64`
- **Linux (x64)**: `pos-printer-linux-amd64`
- **Linux (ARM64)**: `pos-printer-linux-arm64`

### Build from Source

Requirements:
- Go 1.24 or later

```bash
# Clone the repository
git clone <repository-url>
cd pos-printer

# Build for your current platform
go build

# Or use the Makefile for cross-compilation
make build-all
```

### Build for Windows with Docker

Cross-compile a native Windows `.exe` without installing Go or a Windows
toolchain on your machine. The build runs inside a Linux container and writes
the result to `dist/pos-printer-windows.exe`.

```bash
# Using Docker (BuildKit must be enabled for --output):
docker build --target export --output dist .

# Or using Docker Compose:
docker compose run --rm build-windows
```

For Windows on ARM (rare), change `GOARCH` from `amd64` to `arm64` in the
Dockerfile and run the command again.

## Usage

### Starting the Server

```bash
# On Windows
./pos-printer-windows.exe

# On macOS/Linux
./pos-printer-darwin-amd64  # or appropriate binary
```

The server will start on `http://0.0.0.0:3000`

### Request headers (required)

Every endpoint except `/health` requires the client header below, and every
`POST` must be JSON. The server validates headers before any handler runs
(see `middleware/security.go`); missing or invalid headers are rejected with
`403`, and a wrong `Content-Type` with `415`.

| Header | Value | Notes |
|--------|-------|-------|
| `X-POS-Client` | `X-Bagus-Printer` | Required on all endpoints except `/health`. |
| `Content-Type` | `application/json` | Required on `POST` (`charset` allowed). |

Additional rules:

- `Host` is **not restricted**: any name/address works (localhost, LAN IP,
  `.test` domain, tunnel hostname, public-looking name). Browser callers
  are still gated by `Origin` + `X-POS-Client`.
- `Origin`, when present, must be same-origin, a local/private origin, or
  listed in `POS_PRINTER_ALLOWED_ORIGINS`.
- Request bodies are capped at 16 MiB.
- Methods are fixed: `POST /print`, `POST /print-image`, `GET /printers`,
  `GET /test`, `GET /health`.

```bash
# Any request from the web client or curl:
-H "X-POS-Client: X-Bagus-Printer"
```

### Allow the web client's origin (CORS)

`localhost`, `127.0.0.1`, `.test`/`.local`/`.localhost` names and private
(LAN) IPs are allowed automatically, and a page served from the printer's
own host is always allowed. If the page that triggers printing is served
from a real domain (for example `https://pos.example.com`), the browser
sends that domain as the request `Origin` and the server rejects it with a
CORS/`403 origin not allowed` error — a random public website must not be
able to drive the cashier printer.

Allow the domain explicitly by listing it in `POS_PRINTER_ALLOWED_ORIGINS`
(a comma-separated list of `scheme://host[:port]` origins). Set it next to
the binary in `.env` (loaded automatically at startup) or as a real
environment variable:

```bash
# .env — comma-separated, scheme://host[:port]
POS_PRINTER_ALLOWED_ORIGINS=https://pos.example.com,https://app.example.com

# or as a real env var (Linux/macOS):
export POS_PRINTER_ALLOWED_ORIGINS=https://pos.example.com

# Windows (PowerShell):
$env:POS_PRINTER_ALLOWED_ORIGINS = "https://pos.example.com"
```

Matching is case-insensitive and ignores default ports (`:80`/`:443`) and
trailing slashes, so `HTTP://Pos.Example.com:443/` matches the entry
`https://pos.example.com`. On rejection the server logs the exact `Origin`
to allow. `.env` values never override an already-set environment variable.

### API Endpoints

#### 1. List Available Printers

```bash
GET /printers
X-POS-Client: X-Bagus-Printer
```

**Response:**
```json
["POS-80", "Thermal Printer", "Another Printer"]
```

#### 2. Print Raw ESC/POS Data

```bash
POST /print
Content-Type: application/json
X-POS-Client: X-Bagus-Printer

{
  "printerName": "POS-80",
  "escpos": "<base64-encoded-escpos-data>",
  "topOffset": -2
}
```

**Optional `topOffset`** (integer, in lines, range `-50`..`50`, default `0`):
reduces (or increases) the blank space at the top of the receipt before the
payload is sent to the printer. The middleware transforms the decoded
ESC/POS payload server-side; the client template does not need to change.

| Value | Effect |
|-------|--------|
| `0` (or omitted) | Payload is passed through unchanged (byte-identical, previous behaviour). |
| Negative, e.g. `-2` | Drops up to 2 leading blank lines (`LF`/`CR`/`CRLF`) at the start of the content. Stripping stops at the first printable byte, so receipt content is never truncated. |
| Positive, e.g. `2` | Feeds 2 extra lines (`ESC d 2`) before the content. |

The adjustment point is after recognised leading setup sequences
(`ESC @`, `ESC a n`, `ESC ! n`, `GS ! n`, …), so initialisation/alignment
commands stay before the first printed line. Out-of-range values, empty
`escpos`, and negative offsets that would strip the entire payload are
rejected with `400`.

> Note: a negative offset can only remove blank lines that are present in
> the payload. It cannot remove the physical margin between the print head
> and the cutter built into the printer (typically ~12–16 mm); reducing
> that margin is a printer/driver setting (e.g. top-margin / auto-cut feed
> options), not something raw ESC/POS bytes at the start of a job can undo
> on all models.

The same offset is available on the test endpoint for calibration:
`GET /test?printerName=POS-80&topOffset=-2`.

**Response:**
```json
{"success": true}
```

#### 3. Test Print

```bash
GET /test
X-POS-Client: X-Bagus-Printer
```

Prints a test receipt to the default printer (POS-80).

**Response:**
```json
{
  "status": "ok",
  "message": "Test print sent to printer"
}
```

#### 4. Health Check

```bash
GET /health
```

Check server health and status. Useful for monitoring and load balancers.

**Response:**
```json
{
  "status": "healthy",
  "uptime": "1h23m45s",
  "platform": "darwin/arm64",
  "printersCount": 1,
  "serverTime": "2025-12-11T20:56:38+07:00"
}
```

## Platform-Specific Notes

### Windows

- Uses the native Windows Spooler API
- No additional dependencies required
- Supports all printers installed in Windows

### macOS

- Uses CUPS (Common Unix Printing System)
- CUPS is pre-installed on macOS
- Printers must be configured in System Preferences

To list printers:
```bash
lpstat -p
```

To add a printer:
```bash
System Preferences → Printers & Scanners → Add Printer
```

### Linux

- Uses CUPS (Common Unix Printing System)
- CUPS is usually pre-installed on most distributions
- If not installed, install via package manager:

```bash
# Ubuntu/Debian
sudo apt-get install cups

# Fedora/RHEL
sudo dnf install cups

# Arch Linux
sudo pacman -S cups
```

To list printers:
```bash
lpstat -p
```

To add a printer:
```bash
sudo lpadmin -p PrinterName -E -v usb://path/to/printer
```

## Development

### Project Structure

```
pos-printer/
├── main.go                      # HTTP server entry point
├── posprinter/
│   ├── handler.go              # HTTP handlers (platform-agnostic)
│   ├── topoffset.go            # topOffset transform for ESC/POS payloads
│   ├── printer_interface.go   # Printer interface definition
│   ├── printer_windows.go     # Windows implementation
│   ├── printer_darwin.go      # macOS implementation
│   └── printer_linux.go       # Linux implementation
├── Makefile                    # Build automation
└── README.md
```

### Build Tags

The project uses Go build tags to compile platform-specific code:

- `//go:build windows` - Windows-only code
- `//go:build darwin` - macOS-only code
- `//go:build linux` - Linux-only code

### Building for Specific Platforms

```bash
# Build for Windows
make build-windows

# Build for macOS
make build-darwin

# Build for Linux
make build-linux

# Build for all platforms
make build-all

# Clean build artifacts
make clean
```

## Example Usage

### Python Example

```python
import requests
import base64

# List printers
response = requests.get('http://localhost:3000/printers')
printers = response.json()
print(f"Available printers: {printers}")

# Print receipt
escpos_data = b'\x1B\x40'  # ESC @ - Initialize
escpos_data += b'Hello, World!\n'
escpos_data += b'\x1B\x69'  # ESC i - Cut paper

encoded = base64.b64encode(escpos_data).decode('utf-8')

response = requests.post('http://localhost:3000/print', json={
    'printerName': 'POS-80',
    'escpos': encoded
})
print(response.json())
```

### JavaScript Example

```javascript
// List printers
fetch('http://localhost:3000/printers')
  .then(res => res.json())
  .then(printers => console.log('Available printers:', printers));

// Print receipt
const escposData = new Uint8Array([
  0x1B, 0x40,  // ESC @ - Initialize
  ...new TextEncoder().encode('Hello, World!\n'),
  0x1B, 0x69   // ESC i - Cut paper
]);

const base64Data = btoa(String.fromCharCode(...escposData));

fetch('http://localhost:3000/print', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    printerName: 'POS-80',
    escpos: base64Data
  })
})
  .then(res => res.json())
  .then(data => console.log(data));
```

## Troubleshooting

### Windows

**Problem**: Printer not found
- Ensure the printer is installed and visible in "Devices and Printers"
- Check the exact printer name (case-sensitive)

### macOS/Linux

**Problem**: "failed to list printers" or "failed to print"
- Ensure CUPS is running: `sudo systemctl status cups` (Linux) or check System Preferences (macOS)
- Verify printer is configured: `lpstat -p`
- Check printer permissions: `lpstat -v`

**Problem**: Permission denied
- On Linux, ensure your user is in the `lp` or `lpadmin` group:
  ```bash
  sudo usermod -a -G lp $USER
  ```

## License

[Your License Here]

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.
