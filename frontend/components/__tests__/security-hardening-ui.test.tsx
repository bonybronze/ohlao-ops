import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest"
import { LoginPage } from "@/components/auth/login-page"
import { OperationAuditPanel } from "@/features/security/operation-audit-panel"

const mockLogin = vi.fn()
const mockFetchOperationAuditLogs = vi.fn()

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    login: (...args: unknown[]) => mockLogin(...args),
    username: "admin",
    role: "admin",
    isViewer: false,
    totpEnabled: true,
    authDisabled: false,
    logout: vi.fn(),
  }),
}))

vi.mock("@/lib/queries", () => ({
  useAppVersion: () => ({ data: { title: "OPS" } }),
}))

vi.mock("@/features/security/api", () => ({
  fetchOperationAuditLogs: (...args: unknown[]) => mockFetchOperationAuditLogs(...args),
}))

describe("Security hardening UI", () => {
  beforeEach(() => {
    mockLogin.mockReset()
    mockFetchOperationAuditLogs.mockReset()
  })

  it("handles 2-step TOTP login and recovery code toggle", async () => {
    mockLogin
      .mockResolvedValueOnce({ requiresTotp: true })
      .mockResolvedValueOnce({ requiresTotp: false })

    render(<LoginPage />)

    fireEvent.change(screen.getByLabelText("账号"), { target: { value: "admin" } })
    fireEvent.change(screen.getByLabelText("密码"), { target: { value: "StrongPass123!" } })
    fireEvent.click(screen.getByRole("button", { name: "登录" }))

    const totpInput = await screen.findByLabelText("6 位动态验证码")
    expect(totpInput).toBeTruthy()
    expect(mockLogin).toHaveBeenNthCalledWith(1, "admin", "StrongPass123!", false, undefined)

    fireEvent.click(screen.getByRole("button", { name: "无法使用验证器？改用恢复码" }))
    const recoveryInput = await screen.findByLabelText("一次性恢复码")
    fireEvent.change(recoveryInput, { target: { value: "ABCD-EFGH-23" } })
    fireEvent.click(screen.getByRole("button", { name: "验证并登录" }))

    await waitFor(() => {
      expect(mockLogin).toHaveBeenNthCalledWith(2, "admin", "StrongPass123!", false, {
        recoveryCode: "ABCD-EFGH-23",
      })
    })
  })

  it("renders OPS operation audit logs with status and role badges", async () => {
    mockFetchOperationAuditLogs.mockResolvedValue({
      items: [
        {
          id: 1,
          created_at: "2027-01-01T12:00:00Z",
          actor: "admin",
          actor_role: "admin",
          action: "key.reveal",
          method: "POST",
          path: "/api/channels/101/keys/1001/reveal",
          resource_type: "channel",
          resource_id: "101",
          status_code: 200,
          success: true,
          client_ip: "203.0.113.18",
          summary: "查看上游通道明文 API Key",
        },
        {
          id: 2,
          created_at: "2027-01-01T11:55:00Z",
          actor: "viewer",
          actor_role: "viewer",
          action: "settings.update",
          method: "PUT",
          path: "/api/settings/config",
          resource_type: "settings",
          resource_id: "",
          status_code: 403,
          success: false,
          client_ip: "198.51.100.42",
          summary: "只读观察员写操作已被拦截",
        },
      ],
      total: 2,
      page: 1,
      page_size: 20,
    })

    render(<OperationAuditPanel />)

    expect(await screen.findByText("查看上游通道明文 API Key")).toBeTruthy()
    expect(screen.getByText("只读观察员写操作已被拦截")).toBeTruthy()
    expect(screen.getByText("key.reveal")).toBeTruthy()
    expect(screen.getByText("只读")).toBeTruthy()
    expect(screen.getByText("403")).toBeTruthy()
  })
})
