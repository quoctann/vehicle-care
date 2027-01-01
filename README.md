# Xế iu (Vehicle Care)

Sổ tay xe máy cá nhân: ghi số KM, đổ xăng, bảo dưỡng, chi phí, và nhắc khi đến hạn thay
dầu, lốp, bugi... theo KM hoặc theo ngày.

## Cách app hoạt động

App ưu tiên chạy offline. Mọi thao tác được lưu ngay trên thiết bị, rồi đồng bộ lên server
khi có mạng, nên ghi chép được cả khi mất sóng và dùng chung dữ liệu trên nhiều thiết bị.

```text
Giao diện (React PWA) ⇄ IndexedDB trên thiết bị ⇄ đồng bộ ⇄ API (Go) ⇄ PostgreSQL
                                                                └─ Redis (phiên đăng nhập)
```

- Mỗi thay đổi được xếp hàng và gửi lần lượt; gửi lại nhiều lần cũng không bị ghi trùng.
- Hai thiết bị sửa cùng một mục thì bản đồng bộ sau thắng.
- Số KM chỉ thêm, không sửa hay xóa. Nhắc bảo dưỡng được tính từ lần làm gần nhất.
- Đăng nhập bằng email/mật khẩu, hoặc Google nếu được cấu hình.

## Cài đặt

Cần có Go 1.27.5+, Node.js 22, Docker, GNU Make và Bash.

```bash
cp -n .env.example .env
make install
make dev-infra
make migrate-up
make dev
```

| Địa chỉ | |
|---|---|
| http://localhost:5173 | App |
| http://localhost:8080 | API |
| http://localhost:8025 | Hộp thư local, nhận email xác thực và đặt lại mật khẩu |

Không có tài khoản mẫu, hãy đăng ký một tài khoản mới. Ctrl+C dừng app;
`make dev-infra-down` dừng database.

Nếu đăng nhập không giữ phiên, kiểm tra trong `.env`: `FRONTEND_ORIGIN` khớp địa chỉ app
và `COOKIE_SECURE=false` khi chạy HTTP.

## Lệnh thường dùng

| Lệnh | Việc |
|---|---|
| `make dev` | Chạy app và API |
| `make test` | Chạy toàn bộ test |
| `make lint` / `make build` | Kiểm tra code / build |
| `make test-e2e` | Test trên trình duyệt |
| `make generate` | Sinh lại code sau khi sửa `api/openapi.yaml` hoặc câu SQL |
| `make migrate-create name=<ten>` | Tạo migration mới |
| `make vuln` | Quét lỗ hổng dependency |

`make help` liệt kê đầy đủ. Thêm `-fe` hoặc `-be` vào `test`, `lint`, `build`, `dev` để chỉ
chạy một phía.
