# Web Reader v1.9.0

Web Reader 是一个轻量、现代化、全功能包含的 Web 文件树阅读与 Markdown 编辑器。基于 Go 1.24 和 Vue 3 构建，前端生产资源全量内嵌在单个 Go 二进制文件中。

### ✨ 新特性：默认密码与首次登录强制改密
- **开箱即用，无需 CLI 预生成哈希**：启动时自动使用单管理员账号 `admin` 与默认初始密码 `Admin1984`，零配置即可直接部署启动。
- **首次登录强制改密**：密码哈希与改密状态原子持久化至 `$XDG_CONFIG_HOME/web-reader/auth.json`（默认 `~/.config/web-reader/auth.json`，权限 `0600`，配置目录权限 `0700`），与 `settings.json` 解耦并兼容现有 systemd 部署模板；完成改密前，后端会拦截所有业务接口并返回 `403 password_change_required`，仅放行会话查询、改密与退出登录。
- **新增改密接口与弹窗**：
  - 后端新增 `POST /api/auth/change-password`，校验同源请求、限流、原密码及新密码规则（8–72 字节且不可与原密码相同），先持久化再更新内存并通过会话轮换使其他设备的旧 Cookie 立即失效。
  - 前端新增 `ChangePasswordModal.vue`，首次登录直接展示不可关闭的强制改密弹窗（提供“退出登录”按钮，且不提前挂载工作区触发 403）；用户菜单新增“修改密码”入口，并支持监听 `403 password_change_required` 事件。
- **单用户设计不变**：继续保持单管理员账号模型，适合个人本地或私网部署。

### 🧹 精简与重构
- **单轨认证精简**：移除旧的 `hash-password` CLI 子命令、`cmd/web-reader/main_test.go`、`--password-hash` / `WEB_READER_ADMIN_PASSWORD_HASH` 参数及对应覆盖分支，`auth.json` 成为唯一密码来源。
- **文档与模板更新**：更新 `README.md` 与 `deploy/web-reader.env.example`，移除旧的密码哈希配置说明，并补充忘记密码恢复方式（删除 `auth.json` 并重启服务即可恢复 `Admin1984`）。

### 🧪 测试改进
- 新增 `internal/config/auth_test.go`、`web/tests/change-password-modal.test.ts` 以及后端 `TestChangePasswordAndRequirePasswordChanged`、`TestForcedPasswordChangeFlow` 测试，并同步精简 `internal/config/config_test.go`。
- 新增 Playwright `e2e/global-setup.ts`，每次 E2E 运行均基于独立临时 `XDG_CONFIG_HOME` 真实走通首次登录强制改密流程。
