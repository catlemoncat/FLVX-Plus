import { useEffect, useRef, useState } from "react";
import { ShieldCheck, Smartphone } from "lucide-react";

import Network from "@/api/network";
import { safeLogout } from "@/utils/logout";

type Status = {
  enabled: boolean;
  configured: boolean;
  recoveryRemaining: number;
};
type Enrollment = { secret: string; enrollment: string; expiresIn: number };
export function PlusTOTP() {
  const [status, setStatus] = useState<Status | null>(null);
  const [pending, setPending] = useState<Enrollment | null>(null);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(false);
  const [rotate, setRotate] = useState(false);
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [saved, setSaved] = useState(false);
  const flight = useRef(false);
  const mounted = useRef(false);
  const [loadAttempt, setLoadAttempt] = useState(0);

  useEffect(() => {
    mounted.current = true;
    setError("");
    void Network.get<Status>("/user/totp/status")
      .then((r) => {
        if (!mounted.current) return;
        if (r.code === 0 && r.data) setStatus(r.data);
        else setError(r.msg || "无法读取两步验证状态");
      })
      .catch(() => {
        if (mounted.current) setError("无法读取两步验证状态，请检查网络");
      });

    return () => {
      mounted.current = false;
    };
  }, [loadAttempt]);
  const cancel = () => {
    setPending(null);
    setPassword("");
    setCode("");
    setOpen(false);
    setRotate(false);
    setError("");
  };

  async function submit() {
    if (
      flight.current ||
      !status?.configured ||
      !password ||
      !window.isSecureContext
    )
      return;
    const action = status.enabled
      ? rotate
        ? "rotate"
        : "disable"
      : pending
        ? "enable"
        : "begin";

    if (action !== "begin" && !/^\d{6}$/.test(code)) return;
    flight.current = true;
    setBusy(true);
    setError("");
    try {
      if (action === "begin") {
        const r = await Network.post<Enrollment>("/user/totp/begin", {
          password,
        });

        if (!mounted.current) return;
        if (r.code !== 0 || !r.data) {
          setError(r.msg || "生成密钥失败");

          return;
        }
        setPending(r.data);
        setPassword("");

        return;
      }
      const r = await Network.post<{
        changed: boolean;
        recoveryCodes?: string[];
      }>(`/user/totp/${action}`, {
        password,
        code,
        enrollment: pending?.enrollment || "",
      });

      if (!mounted.current) return;
      if (r.code === 0 && r.data?.changed) {
        cancel();
        if (r.data.recoveryCodes?.length) {
          setRecoveryCodes(r.data.recoveryCodes);
          setSaved(false);

          return;
        }
        safeLogout();
        window.location.assign("/");

        return;
      }
      setError(r.msg || "操作失败，请重试");
    } catch {
      if (mounted.current) setError("请求失败，请检查网络及账号状态");
    } finally {
      flight.current = false;
      if (mounted.current) {
        setBusy(false);
        setPassword("");
        setCode("");
      }
    }
  }
  function downloadCodes() {
    const blob = new Blob(
      [
        "FLVX — 一次性恢复码\n请离线保存，每个仅可使用一次。\n\n" +
          recoveryCodes.join("\n") +
          "\n",
      ],
      { type: "text/plain;charset=utf-8" },
    );
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");

    a.href = url;
    a.download = "flvx-recovery-codes.txt";
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  if (recoveryCodes.length)
    return (
      <section
        aria-label="一次性恢复码"
        className="rounded-2xl border border-primary/30 bg-content1 p-5"
      >
        <div className="flex items-center gap-3">
          <ShieldCheck className="h-6 w-6 text-primary" />
          <div>
            <h2 className="font-semibold">保存您的恢复码</h2>
            <p className="text-xs text-default-500">
              仅显示一次 · {recoveryCodes.length} 个 · 每个只能使用一次
            </p>
          </div>
        </div>
        <p className="mt-3 text-sm text-warning">
          旧会话已失效。离开此页后无法重新查看这组明文，请先保存至安全的离线位置。
        </p>
        <div className="mt-3 grid gap-2 rounded-xl bg-content2 p-3 xl:grid-cols-2">
          {recoveryCodes.map((c, i) => (
            <code
              key={i}
              className="break-all select-all rounded-lg border border-default-200 bg-content1 p-2 text-xs sm:text-sm"
            >
              {i + 1}. {c}
            </code>
          ))}
        </div>
        <button
          className="mt-3 rounded-lg border border-default-200 px-3 py-2 text-sm"
          type="button"
          onClick={downloadCodes}
        >
          保存文本文件
        </button>
        <label className="mt-4 flex items-center gap-2 text-sm">
          <input
            checked={saved}
            type="checkbox"
            onChange={(e) => setSaved(e.target.checked)}
          />
          我已安全保存恢复码
        </label>
        <button
          className="mt-3 rounded-lg bg-primary px-4 py-2 text-sm text-white disabled:opacity-50"
          disabled={!saved}
          type="button"
          onClick={() => {
            setRecoveryCodes([]);
            safeLogout();
            window.location.assign("/");
          }}
        >
          完成并重新登录
        </button>
      </section>
    );

  return (
    <section
      aria-label="TOTP 两步验证"
      className="rounded-2xl border border-default-200 bg-content1 p-4"
    >
      <div className="flex items-center gap-3">
        <div className="rounded-xl bg-primary/10 p-2 text-primary">
          <ShieldCheck className="h-5 w-5" />
        </div>
        <div className="flex-1">
          <h2 className="font-semibold">动态验证码 · 两步验证</h2>
          <p className="text-xs text-default-500">密码及通行证密钥登录保护</p>
        </div>
        <span
          className={
            status?.enabled
              ? "text-success text-sm"
              : "text-default-500 text-sm"
          }
        >
          {status ? (status.enabled ? "已启用" : "未启用") : "状态未知"}
        </span>
      </div>
      <p className="mt-3 text-sm text-default-500">
        支持标准 TOTP
        验证器。启用后每次登录需要动态验证码或一次性恢复码。启用、关闭或重新生成恢复码会撤销旧面板会话。丢失验证器时可在登录页用密码与恢复码重置。
      </p>
      {!window.isSecureContext && (
        <p className="mt-2 text-sm text-warning">
          请通过 HTTPS 或本地测试地址进行配置。
        </p>
      )}
      {status && !status.configured && (
        <p className="mt-2 text-sm text-warning">
          服务端尚未配置有效的 TOTP 加密密钥；如已启用，请恢复原密钥。
        </p>
      )}
      {status?.enabled && (
        <p className="mt-2 text-sm text-default-500">
          剩余恢复码：<strong>{status.recoveryRemaining}</strong> / 10
          {status.recoveryRemaining === 0 && " · 请及时生成"}
        </p>
      )}
      {!open && status?.configured && window.isSecureContext && (
        <button
          className="mt-3 rounded-lg border border-default-200 px-3 py-2 text-sm"
          type="button"
          onClick={() => {
            setRotate(false);
            setOpen(true);
            setError("");
          }}
        >
          {status.enabled ? "关闭两步验证" : "设置两步验证"}
        </button>
      )}
      {!open &&
        status?.enabled &&
        status.configured &&
        window.isSecureContext && (
          <button
            className="mt-3 ml-2 rounded-lg bg-primary/10 text-primary px-3 py-2 text-sm"
            type="button"
            onClick={() => {
              setRotate(true);
              setOpen(true);
              setError("");
            }}
          >
            生成新恢复码
          </button>
        )}
      {open && (
        <form
          className="mt-3 space-y-3 rounded-xl border border-default-200 p-3"
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          {rotate && (
            <p className="text-sm text-warning">
              生成后旧恢复码全部失效，并退出所有旧面板会话。
            </p>
          )}
          {pending && (
            <div className="space-y-2 rounded-lg bg-content2 p-3">
              <div className="flex items-center gap-2 font-medium text-sm">
                <Smartphone className="h-4 w-4" />
                在验证器中手动添加账户
              </div>
              <p className="text-xs text-default-500">
                类型：基于时间（30 秒），SHA-1，6 位数字。密钥仅在本步骤显示，5
                分钟内确认。请勿截图分享。
              </p>
              <code className="block break-all select-all rounded border border-default-200 p-2 text-sm">
                {pending.secret}
              </code>
              <p className="text-xs text-warning">
                启用后请等待下一组验证码再登录。
              </p>
            </div>
          )}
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
          {(pending || status?.enabled) && (
            <label className="block text-sm">
              动态验证码
              <input
                required
                autoComplete="one-time-code"
                className="mt-1 block w-full rounded-lg border border-default-200 bg-content2 px-3 py-2"
                disabled={busy}
                inputMode="numeric"
                maxLength={6}
                pattern="[0-9]{6}"
                type="text"
                value={code}
                onChange={(e) =>
                  setCode(e.target.value.replace(/[^0-9]/g, "").slice(0, 6))
                }
              />
            </label>
          )}
          <div className="flex flex-wrap gap-2">
            <button
              className="rounded-lg bg-primary px-3 py-2 text-sm text-white disabled:opacity-50"
              disabled={
                busy ||
                !password ||
                !!((pending || status?.enabled) && code.length !== 6)
              }
              type="submit"
            >
              {busy
                ? "处理中…"
                : status?.enabled
                  ? rotate
                    ? "确认生成新恢复码"
                    : "确认关闭"
                  : pending
                    ? "确认启用"
                    : "生成验证器密钥"}
            </button>
            <button
              className="rounded-lg border border-default-200 px-3 py-2 text-sm"
              disabled={busy}
              type="button"
              onClick={cancel}
            >
              取消
            </button>
          </div>
        </form>
      )}
      {error && (
        <p className="mt-2 text-sm text-danger" role="alert">
          {error}
          {!status && (
            <>
              {" "}
              <button
                className="ml-2 underline"
                type="button"
                onClick={() => setLoadAttempt((n) => n + 1)}
              >
                重试
              </button>
            </>
          )}
        </p>
      )}
    </section>
  );
}
