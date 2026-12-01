# gitboard

[English](README.md) · **Tiếng Việt**

Dashboard dòng lệnh tốc độ cao giúp theo dõi các Git repository trên máy — phát hiện nhanh các thay đổi chưa commit, commit chưa push, nhánh bị lệch (`ahead`/`behind`), stash và các trạng thái Git đặc biệt.

```text
gitboard  5 repos • 1 dirty • 2 unpushed • 1 behind • 2 clean
STATUS       REPO                  BRANCH            CHANGES         SYNC          UPDATED     LAST COMMIT
─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
DIRTY+PUSH   api-server            main              +1 ~2 ?1        ↑2            18m ago     feat(auth): validate session expiry
DIRTY        web-client            feat/dashboard    ~3              synced        2h ago      ui: polish responsive header
UNPUSHED     dotfiles              main              -               ↑1            3d ago      chore: update neovim plugins
BEHIND       notes                 main              -               ↓2            5d ago      docs: add weekly study notes
CLEAN        cli-tools             main              -               synced        1w ago      release: v1.2.0
```

## Tính năng nổi bật

- **Quét song song cục bộ cực nhanh**: tự động tìm kiếm Git repository trong các thư mục gốc được cấu hình và kiểm tra trạng thái đồng thời, không bị khựng bởi kết nối mạng.
- **Theo dõi toàn diện trạng thái repository**: hiển thị file staged, đã sửa (`modified`), chưa theo dõi (`untracked`), xung đột (`conflict`), số commit `ahead ↑` / `behind ↓`, cảnh báo thiếu remote hoặc upstream, số lượng stash, trạng thái `detached HEAD` và các thao tác đang dở dang (`merging`, `rebasing`, `cherry-picking`, `reverting`, `bisecting`).
- **Quy trình Hybrid TUI + CLI**:
  - Dashboard Bubble Tea tương tác mặc định với bố cục split-pane tự động thích ứng (chia cột ngang trên terminal rộng, xếp dọc trên terminal hẹp), hiển thị danh sách file chưa commit, commit chưa push và lịch sử commit gần nhất.
  - Hỗ trợ chế độ không tương tác `--once` (bảng tóm tắt) và `--json` để xem nhanh hoặc kết hợp với script.
- **Thao tác Git & workspace an toàn theo yêu cầu**: chạy `fetch` cho một hoặc tất cả repo (non-interactive), `push` kèm xác nhận `[y/N]`, `pull --ff-only`, mở ngay `$SHELL` hoặc `$EDITOR` tại thư mục repo đang chọn, hoặc mở trang remote trên trình duyệt.

## Cài đặt

### Cài qua Go

Yêu cầu Go 1.25 trở lên:

```bash
go install github.com/khoatadev/gitboard/cmd/gitboard@latest
```

### Biên dịch từ mã nguồn

```bash
git clone https://github.com/khoatadev/gitboard.git
cd gitboard
go build -ldflags "-X github.com/khoatadev/gitboard/internal/cli.Version=0.1.0" -o ~/.local/bin/gitboard ./cmd/gitboard
```

## Bắt đầu nhanh

Khởi tạo file cấu hình mẫu (tự động nhận diện `~/Projects` nếu có, nếu không sẽ dùng thư mục hiện tại):

```bash
gitboard init
```

Mở dashboard tương tác:

```bash
gitboard
```

Hoặc quét trực tiếp các thư mục / repository chỉ định:

```bash
gitboard ~/Projects ~/work/solo-repo
```

## Cách sử dụng CLI

```text
gitboard [flags] [paths...]
gitboard <command> [arguments]
```

### Lệnh con (Subcommands)

| Lệnh | Mô tả |
| --- | --- |
| `gitboard init [--force] [--config PATH]` | Tạo file cấu hình mẫu `~/.config/gitboard/config.toml` |
| `gitboard add <path> [--config PATH]` | Thêm thư mục gốc hoặc repository lẻ vào cấu hình |
| `gitboard remove <path> [--config PATH]` | Xóa thư mục gốc hoặc repository khỏi cấu hình |
| `gitboard help` | Hiển thị hướng dẫn CLI |

### Tùy chọn (Flags)

| Flag | Mô tả |
| --- | --- |
| `--once`, `-1` | In bảng trạng thái một lần rồi thoát |
| `--json` | Xuất thống kê tổng quan và danh sách repository dưới dạng JSON |
| `--fetch`, `-f` | Chạy `git fetch --all --prune` trước khi hiển thị |
| `--attention`, `-a` | Chỉ hiển thị các repository cần chú ý (dirty, unpushed, behind, trạng thái đặc biệt hoặc lỗi) |
| `--dirty`, `-d` | Chỉ hiển thị các repository có thay đổi chưa commit |
| `--unpushed`, `-u` | Chỉ hiển thị các repository có commit chưa push hoặc chưa có upstream/remote |
| `--sort <mode>` | Thứ tự sắp xếp: `attention` (mặc định), `recent`, hoặc `name` |
| `--depth <n>` | Ghi đè độ sâu tối đa khi quét thư mục |
| `--config <path>` | Chỉ định đường dẫn file cấu hình tùy chọn |
| `--no-color` | Tắt màu ANSI trong output của `--once` |
| `--version`, `-v` | In phiên bản và thoát |
| `--help`, `-h` | Hiển thị trợ giúp và thoát |

### Ví dụ

```bash
# Xem nhanh các repo đang cần chú ý
gitboard --once --attention

# Fetch toàn bộ repo không tương tác trước khi in bảng trạng thái
gitboard --once --fetch

# Xuất JSON để xử lý tiếp bằng jq
gitboard --json | jq '.repos[] | select(.ahead > 0) | .name'

# Ghim thêm một repository lẻ nằm ngoài ~/Projects
gitboard add ~/.dotfiles
```

## Phím tắt trong TUI

| Phím | Chức năng |
| --- | --- |
| `j` / `↓`, `k` / `↑` | Di chuyển con trỏ xuống / lên |
| `g` / `Home`, `G` / `End` | Nhảy lên đầu / xuống cuối danh sách |
| `PgUp` / `PgDn` | Cuộn lên / xuống theo trang |
| `1`..`5` | Lọc nhanh: All / Attention / Dirty / Unpushed / Clean |
| `Tab` / `Shift+Tab` | Chuyển qua lại giữa các tab lọc |
| `/` | Tìm theo tên repository, branch hoặc đường dẫn (`Enter` giữ bộ lọc, `Esc` xóa tìm kiếm) |
| `s` | Đổi kiểu sắp xếp (`Attention` → `Recent` → `Name`) |
| `d` | Ẩn / hiện khung chi tiết |
| `r` | Làm mới toàn bộ repository (quét cục bộ) |
| `f` / `F` | Fetch repository đang chọn / Fetch tất cả repository |
| `p` | Push repository đang chọn (hỏi xác nhận `[y/N]`; tự chạy `push -u` nếu chưa có upstream) |
| `P` | Pull repository đang chọn (`git pull --ff-only`) |
| `Enter` | Mở `$SHELL` tại thư mục repository đang chọn và tự refresh khi thoát |
| `e` | Mở repository đang chọn bằng `$VISUAL` / `$EDITOR` / `nvim` và tự refresh khi thoát |
| `o` | Mở URL remote của repository trên trình duyệt |
| `?` | Mở / đóng bảng trợ giúp phím tắt |
| `q` / `Ctrl+C` | Thoát |

## Cấu hình

`gitboard` đọc cấu hình tại `~/.config/gitboard/config.toml` (hoặc `$XDG_CONFIG_HOME/gitboard/config.toml`):

```toml
# Các thư mục cha được quét đệ quy (tối đa max_depth cấp)
roots = ["~/Projects"]

# Các repository riêng lẻ nằm ngoài thư mục gốc
repos = ["~/.dotfiles"]

# Độ sâu đệ quy tối đa khi quét thư mục gốc
max_depth = 3

# Tên các thư mục được bỏ qua khi tìm kiếm
ignore = [
  "node_modules",
  ".git",
  ".cache",
  "vendor",
  "target",
  "dist",
  "build",
  ".venv",
  "venv",
  "__pycache__",
  ".idea",
  ".vscode",
]
```

Nếu chưa có file cấu hình và không truyền đường dẫn qua CLI, `gitboard` sẽ tự động quét `~/Projects` (nếu tồn tại) hoặc thư mục làm việc hiện tại.

## Giấy phép

[MIT](LICENSE)
