import { useState, useRef, useEffect } from "react";
import { ShieldCheck } from "lucide-react";

import Network from "@/api/network";

type LoginEvent = { at: number; method: string };
const labels: Record<string, string> = {
  password: "账号密码登录",
  passkey: "通行证密钥登录",
  "password-recovery": "密码 + 恢复码登录",
  "passkey-recovery": "通行证密钥 + 恢复码登录",
  "recovery-reset": "恢复码重置验证器",
  "recovery-rotate": "重新生成恢复码",
  "totp-enable": "启用两步验证",
  "totp-disable": "关闭两步验证",
};

export function PlusLoginHistory() {
  const [events, setEvents] = useState<LoginEvent[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const request = useRef(0);

  useEffect(
    () => () => {
      request.current++;
    },
    [],
  );
  async function load() {
    const id = ++request.current;

    setBusy(true);
    setError("");
    try {
      const res = await Network.get<LoginEvent[]>("/user/login-history");

      if (request.current !== id) return;
      if (res.code === 0 && Array.isArray(res.data)) {
        setEvents(res.data);
      } else {
        setEvents(null);
        setError(res.msg || "读取失败");
      }
    } catch {
      if (request.current === id) {
        setEvents(null);
        setError("读取失败");
      }
    } finally {
      if (request.current === id) setBusy(false);
    }
  }

  return (
    <section
      aria-label="近期安全活动"
      className="rounded-2xl border border-default-200 bg-content1 p-4"
    >
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <ShieldCheck className="h-5 w-5 text-primary" />
          <h2 className="font-semibold">近期安全活动</h2>
        </div>
        <button
          className="rounded-lg border border-default-200 px-3 py-2 text-xs disabled:opacity-50"
          disabled={busy}
          type="button"
          onClick={() => void load()}
        >
          {busy ? "读取中…" : events ? "刷新" : "查看"}
        </button>
      </div>
      <p className="mt-2 text-xs text-default-500">
        仅当前账号；最近 7 天最多 30
        条，服务端保存，主控重启后仍可读取；记录不代表在线会话。
      </p>
      {error && (
        <p className="mt-3 text-sm text-danger" role="alert">
          {error}
        </p>
      )}
      {events && (
        <div className="mt-3 max-h-64 divide-y divide-default-200 overflow-auto">
          {events.length === 0 ? (
            <p className="py-3 text-sm text-default-500">暂无记录</p>
          ) : (
            events.map((e, i) => (
              <div
                key={`${e.at}:${i}`}
                className="flex flex-wrap justify-between gap-2 py-3 text-sm"
              >
                <span>{labels[e.method] || "其他安全操作"}</span>
                <time
                  className="text-default-500"
                  dateTime={new Date(e.at).toISOString()}
                >
                  {new Date(e.at).toLocaleString("zh-CN")}
                </time>
              </div>
            ))
          )}
        </div>
      )}
    </section>
  );
}
