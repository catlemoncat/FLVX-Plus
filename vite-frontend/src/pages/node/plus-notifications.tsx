import { useEffect, useRef, useState } from "react";
import { Bell } from "lucide-react";

import Network from "@/api/network";
type View = {
  source: string;
  enabled: boolean;
  configured: boolean;
  keyReady: boolean;
  chatId: string;
};
const input =
  "mt-1 w-full rounded-lg border border-default-200 bg-content1 p-2 text-sm";

export function PlusNotifications() {
  const [v, setV] = useState<View | null>(null),
    [enabled, setEnabled] = useState(false),
    [chat, setChat] = useState(""),
    [token, setToken] = useState(""),
    [busy, setBusy] = useState(false),
    [msg, setMsg] = useState("");
  const mounted = useRef(false),
    flight = useRef(false);
  const [loadAttempt, setLoadAttempt] = useState(0),
    [loading, setLoading] = useState(true);

  useEffect(() => {
    mounted.current = true;
    setLoading(true);
    setMsg("");
    void Network.get<View>("/monitor/alerts/notifications")
      .then((r) => {
        if (!mounted.current) return;
        if (r.code === 0 && r.data) {
          setV(r.data);
          setEnabled(r.data.enabled);
          setChat(r.data.chatId);
        } else setMsg(r.msg || "读取失败");
      })
      .catch(() => {
        if (mounted.current) setMsg("读取失败，请检查网络");
      })
      .finally(() => {
        if (mounted.current) setLoading(false);
      });

    return () => {
      mounted.current = false;
    };
  }, [loadAttempt]);
  async function run(action: "save" | "test") {
    if (!v || flight.current) return;
    flight.current = true;
    setBusy(true);
    setMsg("");
    try {
      const r = await Network.post<View>(
        "/monitor/alerts/notifications",
        action === "test"
          ? { action }
          : { action, enabled, token, chatId: chat },
      );

      if (!mounted.current) return;
      if (r.code === 0 && r.data) {
        setV(r.data);
        if (action === "save") {
          setEnabled(r.data.enabled);
          setChat(r.data.chatId);
          setToken("");
        }
        setMsg(
          action === "test"
            ? "Telegram 已确认测试发送。"
            : "设置已保存，下一轮检测使用新配置。",
        );
      } else setMsg(r.msg || "请求失败");
    } catch {
      if (mounted.current) setMsg("请求失败，请检查网络");
    } finally {
      flight.current = false;
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <details className="mb-6 rounded-2xl border border-default-200 bg-content1 p-4 sm:p-5">
      <summary className="flex cursor-pointer items-center gap-3 font-semibold">
        <span className="rounded-xl bg-primary/10 p-2 text-primary">
          <Bell className="h-5 w-5" />
        </span>
        Telegram 通知设置
      </summary>
      {!v &&
        (loading ? (
          <p className="mt-3 text-sm text-default-500">正在读取配置…</p>
        ) : (
          <button
            className="mt-3 rounded-lg border border-default-200 px-4 py-2 text-sm"
            type="button"
            onClick={() => setLoadAttempt((n) => n + 1)}
          >
            重新读取配置
          </button>
        ))}
      {v && (
        <div className="mt-4 space-y-3">
          <p className="text-sm text-default-500">
            配置来源：{v.source === "panel" ? "面板加密存储" : "环境变量"} ·{" "}
            {v.configured ? "已配置" : "未配置"}
            。保存后才会改变后台通知。测试发送仅使用已保存配置。
          </p>
          {!v.keyReady && (
            <p className="text-warning text-sm">
              面板保存需先配置 FLVX_PLUS_NOTIFICATION_KEY。
            </p>
          )}
          <label className="flex items-center gap-2 text-sm">
            <input
              checked={enabled}
              disabled={busy}
              type="checkbox"
              onChange={(e) => setEnabled(e.target.checked)}
            />
            启用 Telegram（关闭并保存会清除凭证）
          </label>
          {enabled && (
            <div className="grid gap-3 md:grid-cols-2">
              <label className="text-sm">
                Bot Token
                <input
                  autoComplete="off"
                  className={input}
                  disabled={busy}
                  placeholder="留空保留已保存 Token"
                  type="password"
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
              </label>
              <label className="text-sm">
                Chat ID
                <input
                  autoComplete="off"
                  className={input}
                  disabled={busy}
                  value={chat}
                  onChange={(e) => setChat(e.target.value)}
                />
              </label>
            </div>
          )}
          <div className="flex flex-wrap gap-2">
            <button
              className="rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
              disabled={busy || !v.keyReady}
              type="button"
              onClick={() => void run("save")}
            >
              保存设置
            </button>
            <button
              className="rounded-lg border border-default-200 px-4 py-2 text-sm disabled:opacity-50"
              disabled={busy || !v.configured}
              type="button"
              onClick={() => void run("test")}
            >
              测试已保存配置
            </button>
          </div>
        </div>
      )}
      {msg && (
        <p className="mt-3 text-sm text-default-600" role="status">
          {msg}
        </p>
      )}
    </details>
  );
}
