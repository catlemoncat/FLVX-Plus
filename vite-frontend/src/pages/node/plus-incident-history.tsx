import { useCallback, useEffect, useRef, useState } from "react";
import { Bell, History, RefreshCw } from "lucide-react";

import Network from "@/api/network";
import { useVisibleInterval } from "@/hooks/use-visible-interval";

type Alert = {
  nodeId: number;
  name: string;
  kind: string;
  severity: string;
  value?: number;
  metricAt: number;
};
type Event = {
  id: number;
  at: number;
  alert: Alert;
  transition: string;
  delivery: string;
};
type View = {
  lastPoll: number;
  active: Alert[];
  events: Event[];
  telegram: boolean;
  enabled: boolean;
  serverAt: number;
};
const kinds: Record<string, string> = {
  offline: "节点离线",
  stale: "监控过期",
  invalid: "指标异常",
  cpu: "CPU 使用率",
  memory: "内存使用率",
  disk: "磁盘使用率",
};
const transitions: Record<string, string> = {
  opened: "触发",
  recovered: "恢复",
  retired: "节点移除",
};
const deliveries: Record<string, string> = {
  disabled: "未启用通知",
  pending: "待发送",
  attempted: "结果待确认",
  retry: "发送失败，等待重试",
  sent: "已确认发送",
  failed: "发送失败（已放弃重试）",
};
const date = (at: number) => new Date(at).toLocaleString("zh-CN");

export function PlusIncidentHistory() {
  const [view, setView] = useState<View | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState("all");
  const seq = useRef(0);
  const inFlight = useRef(false);
  const refresh = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    const id = ++seq.current;

    setBusy(true);
    try {
      const res = await Network.get<View>("/monitor/alerts/history");

      if (id !== seq.current) return;
      if (
        res.code !== 0 ||
        !res.data ||
        !Array.isArray(res.data.events) ||
        !Array.isArray(res.data.active)
      ) {
        setView(null);
        setError(res.msg || "读取持续告警失败");

        return;
      }
      setView(res.data);
      setError("");
    } catch {
      if (id === seq.current) {
        setView(null);
        setError("读取持续告警失败");
      }
    } finally {
      if (id === seq.current) {
        inFlight.current = false;
        setBusy(false);
      }
    }
  }, []);

  useEffect(() => {
    void refresh();

    return () => {
      seq.current++;
      inFlight.current = false;
    };
  }, [refresh]);
  useVisibleInterval(refresh, 30000);
  const current =
    view &&
    view.enabled &&
    view.lastPoll > 0 &&
    view.serverAt - view.lastPoll <= 90000 &&
    view.lastPoll <= view.serverAt;
  const events =
    view?.events.filter((e) => filter === "all" || e.transition === filter) ||
    [];

  return (
    <section
      aria-label="持续告警历史"
      className="mb-6 rounded-2xl border border-default-200 bg-content1 p-4 sm:p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="rounded-xl bg-primary/10 p-3 text-primary">
            <Bell className="h-5 w-5" />
          </span>
          <div>
            <h2 className="font-semibold text-foreground">持续告警与通知</h2>
            <p className="text-xs text-default-500">
              三轮确认 · 事件历史 · 可选 Telegram
            </p>
          </div>
        </div>
        <button
          className="flex items-center gap-2 rounded-lg border border-default-200 px-3 py-2 text-sm disabled:opacity-50"
          disabled={busy}
          type="button"
          onClick={() => void refresh()}
        >
          <RefreshCw className="h-4 w-4" />
          刷新
        </button>
      </div>
      {error ? (
        <p className="mt-3 text-sm text-danger" role="alert">
          {error}
        </p>
      ) : !view ? (
        <p className="mt-3 text-sm text-default-500">读取记录中…</p>
      ) : (
        <>
          <div className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-3">
            <div className="rounded-xl bg-default-100 p-3">
              <p className="text-xs text-default-500">已确认未恢复</p>
              <p className="mt-1 text-2xl font-semibold tabular-nums">
                {current ? view.active.length : "—"}
              </p>
            </div>
            <div className="rounded-xl bg-default-100 p-3">
              <p className="text-xs text-default-500">历史事件</p>
              <p className="mt-1 text-2xl font-semibold tabular-nums">
                {view.events.length}
              </p>
            </div>
            <div className="col-span-2 rounded-xl bg-default-100 p-3 sm:col-span-1">
              <p className="text-xs text-default-500">Telegram 配置</p>
              <p className="mt-1 font-semibold">
                {view.telegram ? "已配置" : "未启用"}
              </p>
            </div>
          </div>
          <p
            className={`mt-3 text-xs ${current ? "text-default-500" : "text-warning"}`}
          >
            {view.lastPoll
              ? `最近检查：${date(view.lastPoll)}`
              : "后台任务尚未完成首次检查"}
            {current
              ? ""
              : view.enabled
                ? " · 当前状态未确认"
                : " · 后台检查已关闭"}
            。最多保留300条历史；数据缺失不判定为资源恢复。
          </p>
          {view.active.length > 0 && (
            <div className="mt-3 max-h-64 space-y-2 overflow-auto">
              {view.active.map((a, i) => (
                <div
                  key={`${a.nodeId}:${a.kind}:${i}`}
                  className="flex flex-wrap items-center gap-2 rounded-lg border border-default-200 p-3"
                >
                  <span
                    className={`text-xs font-semibold ${a.severity === "critical" ? "text-danger" : "text-warning"}`}
                  >
                    {a.severity === "critical" ? "严重" : "警告"}
                  </span>
                  <span className="min-w-0 flex-1 break-all text-sm">
                    {a.name} · {kinds[a.kind] || a.kind}
                  </span>
                  <span className="text-xs text-default-500">
                    {a.value === undefined
                      ? "尚未恢复"
                      : `最近异常值 ${a.value.toFixed(1)}%`}
                  </span>
                </div>
              ))}
            </div>
          )}
          <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
            <button
              aria-expanded={open}
              className="flex items-center gap-2 text-sm font-medium text-primary"
              type="button"
              onClick={() => setOpen((v) => !v)}
            >
              <History className="h-4 w-4" />
              {open ? "收起" : "展开"}历史记录
            </button>
            {open && (
              <select
                aria-label="事件筛选"
                className="rounded-lg border border-default-200 bg-content1 px-2 py-1 text-sm"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              >
                <option value="all">全部事件</option>
                <option value="opened">触发</option>
                <option value="recovered">恢复</option>
                <option value="retired">移除</option>
              </select>
            )}
          </div>
          {open && (
            <div className="mt-3 max-h-96 space-y-2 overflow-auto">
              {!events.length ? (
                <p className="text-sm text-default-500">暂无匹配的事件</p>
              ) : (
                events.map((e) => (
                  <article
                    key={e.id}
                    className="rounded-lg border border-default-200 p-3"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`text-xs font-semibold ${e.transition === "recovered" ? "text-success" : e.transition === "opened" ? "text-warning" : "text-default-500"}`}
                      >
                        {transitions[e.transition] || e.transition}
                      </span>
                      <span className="min-w-0 flex-1 break-all text-sm font-medium">
                        {e.alert.name} · {kinds[e.alert.kind] || e.alert.kind}
                      </span>
                      <span className="text-xs text-default-500">
                        {deliveries[e.delivery] || e.delivery}
                      </span>
                    </div>
                    <p className="mt-1 text-xs text-default-500">
                      #{e.id} · {date(e.at)}
                      {e.transition === "opened" && e.alert.value !== undefined
                        ? ` · ${e.alert.value.toFixed(1)}%`
                        : ""}
                    </p>
                  </article>
                ))
              )}
            </div>
          )}
        </>
      )}
    </section>
  );
}
