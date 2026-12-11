import { useState, useRef } from "react";
import { ShieldCheck, LogOut } from "lucide-react";

import Network from "@/api/network";
import { safeLogout } from "@/utils/logout";
export function PlusSessionSecurity() {
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inFlight = useRef(false);

  async function revoke() {
    if (inFlight.current || !password) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    try {
      const res = await Network.post<{ revoked: boolean }>(
        "/user/sessions/revoke-all",
        { password },
      );

      if (res.code === 0 && res.data?.revoked === true) {
        setPassword("");
        safeLogout();
        window.location.assign("/");

        return;
      }
      setError(res.msg || "撤销失败，请重新确认登录状态");
    } catch {
      setError("请求失败，请检查网络后重新登录确认");
    } finally {
      setPassword("");
      inFlight.current = false;
      setBusy(false);
    }
  }

  return (
    <section
      aria-label="登录会话安全"
      className="rounded-2xl border border-default-200 bg-content1 p-4"
    >
      <div className="flex items-center gap-2">
        <ShieldCheck className="h-5 w-5 text-primary" />
        <h2 className="font-semibold">登录会话安全</h2>
      </div>
      <p className="mt-2 text-sm text-default-500">
        使当前账号已经签发的面板登录 Token
        失效（包括本设备）。不会更改密码、流量配额或服务器转发规则。
      </p>
      {!open ? (
        <button
          className="mt-3 inline-flex items-center gap-2 rounded-lg border border-default-200 px-3 py-2 text-sm"
          type="button"
          onClick={() => {
            setOpen(true);
            setError("");
          }}
        >
          <LogOut className="h-4 w-4" />
          退出所有面板会话
        </button>
      ) : (
        <form
          className="mt-3 space-y-3 rounded-xl border border-default-200 p-3"
          onSubmit={(e) => {
            e.preventDefault();
            void revoke();
          }}
        >
          <p className="text-sm text-danger">
            确认后本设备也需要重新登录。已经建立的管理 WebSocket
            将在下一次认证检查时断开。
          </p>
          <label className="block text-sm">
            当前密码
            <input
              required
              autoComplete="current-password"
              className="mt-1 block w-full rounded-lg border border-default-200 bg-content2 px-3 py-2"
              disabled={busy}
              maxLength={1024}
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </label>
          {error && (
            <p className="text-sm text-danger" role="alert">
              {error}
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            <button
              className="rounded-lg bg-danger px-3 py-2 text-sm text-white disabled:opacity-50"
              disabled={busy || !password}
              type="submit"
            >
              {busy ? "处理中…" : "确认撤销全部会话"}
            </button>
            <button
              className="rounded-lg border border-default-200 px-3 py-2 text-sm"
              disabled={busy}
              type="button"
              onClick={() => {
                setOpen(false);
                setPassword("");
                setError("");
              }}
            >
              取消
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
