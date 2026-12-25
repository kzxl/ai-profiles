# ai-profiles (`aip`)

[English](README.md) · [Kiến trúc](ARCHITECTURE.md) · [Changelog](CHANGELOG.md)

Giữ nhiều tài khoản AI CLI **của chính bạn, mua hợp lệ** cùng đăng nhập trên một máy, chạy song song, và cho các agent điều phối chạy task headless trên đúng tài khoản được chọn.

Mỗi profile có một thư mục home riêng cho CLI, chọn qua biến home chính thức của CLI đó và chỉ đặt cho tiến trình con. Một file `aip.exe` gồm:

- **CLI**: quản lý profile, chạy CLI dưới một profile, chạy task headless (`aip exec`)
- **Web UI + HTTP API**: `aip serve` (chỉ loopback, có token)
- **MCP server**: `aip mcp` cho Cursor, Claude Code, Codex hoặc MCP client bất kỳ

CLI có sẵn: OpenAI Codex, Claude Code, Grok, OpenCode, Gemini CLI, Qwen Code (chạy task được); Kimi Code CLI, Charm Crush (chỉ profile). CLI khác thêm bằng một file adapter JSON, không cần code. Chi tiết từng CLI xem [README.md](README.md).

## Mục đích sử dụng

Dành cho một người tách các tài khoản của mình (cá nhân, công việc, từng khách hàng). aip **không**:

- tự đổi hoặc xoay vòng tài khoản khi một tài khoản hết hạn mức, cũng không chia tải giữa các tài khoản. Bên điều phối phải tự chọn profile cho từng task;
- đọc, sao chép, xuất hay đồng bộ thông tin đăng nhập. Mỗi profile đăng nhập bằng lệnh login của chính CLI đó và CLI tự giữ token;
- cho agent tạo, xoá hay đăng nhập profile qua MCP/HTTP (MCP chỉ liệt kê profile và chạy task).

Chia sẻ tài khoản, bán lại quyền truy cập, hoặc xoay vòng tài khoản để né giới hạn sử dụng là vi phạm điều khoản của nhà cung cấp.

## Cài đặt

Tải `aip.exe` ở [bản release mới nhất](https://github.com/kzxl/ai-profiles/releases/latest) rồi đặt vào thư mục có trong `PATH`, hoặc tự build:

```powershell
go build -o bin\aip.exe ./cmd/aip      # Go 1.26+
go test ./...
```

Nền tảng chính là Windows; phần lõi cũng build được trên Linux và macOS. Dữ liệu nằm ở `%USERPROFILE%\.ai-profiles` (đổi bằng `AIP_HOME`).

## Bắt đầu nhanh

```powershell
aip tools                          # các CLI hỗ trợ, phiên bản đã cài, phiên bản tối thiểu
aip add claude work                # tạo profile mới rồi đăng nhập trong đó
aip scan --import                  # đăng ký các home CLI đã có sẵn trên máy, giữ nguyên
aip list                           # tài khoản, trạng thái login, hạn mức, cooldown của từng profile
aip run claude work                # mở claude tương tác dưới profile "work"
aip doctor --probe claude/work     # gửi một prompt rất nhỏ để xác nhận login còn dùng được
aip set gemini work --env GOOGLE_CLOUD_PROJECT=my-project   # biến môi trường (không bí mật) cho profile
aip serve                          # Web UI ở http://127.0.0.1:7878
```

## Dùng với agent

```powershell
aip connect install cursor         # hoặc codex, claude: đăng ký aip làm MCP server
aip exec codex work --cwd E:\repo "Tóm tắt repo này"
aip exec claude work --worktree --sandbox workspace-write --cwd . "Thêm validate input"
aip apply <id>                     # đưa thay đổi của task vào working tree; hoặc aip discard <id>
```

- Task chỉ chạy với sandbox `read-only` (mặc định) hoặc `workspace-write`, không bao giờ full access.
- Profile chạm giới hạn sẽ vào cooldown; task mới bị từ chối kèm `retryAfterSec`. `--wait-cooldown` xếp hàng trên **chính profile đó** đến khi hết giới hạn, không chuyển sang tài khoản khác.
- `--worktree` chạy task trong git worktree riêng, bạn xem diff rồi Apply hoặc Discard.
- MCP client chạy bản sao `.ai-profiles\runtime\aip.exe` nên không khoá file aip khi bạn build lại hay cập nhật.

[z-crew](https://github.com/kzxl/z-plugin) (1.23.0+) có driver `aip-cli`: mỗi member chạy trên một profile cố định, chỉ được gọi theo `memberId` và không bao giờ failover sang tài khoản khác. Ví dụ cấu hình ở [README.md](README.md#agents-and-orchestrators).

Toàn bộ lệnh, endpoint HTTP và công cụ MCP: [README.md](README.md). Cấu trúc code và cách viết adapter: [ARCHITECTURE.md](ARCHITECTURE.md).

## Giấy phép

[MIT](LICENSE)
