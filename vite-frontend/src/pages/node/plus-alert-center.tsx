import { useEffect, useState, useRef, useCallback } from "react";
import { Activity, AlertTriangle, RefreshCw } from "lucide-react";

import Network from "@/api/network";
import { useVisibleInterval } from "@/hooks/use-visible-interval";

type Alert = {
  nodeId: number;
  name: string;
  kind: string;
  severity: string;
  value?: number;
  threshold?: number;
  metricAt: number;
};
type Snapshot = {
  at: number;
  total: number;
  offline: number;
  fresh: number;
  missing: number;
  alerts: Alert[];
  thresholds?: { cpu: number; memory: number; disk: number; critical: number };
};
const labels: Record<string, string> = {
  offline: "节点离线",
  stale: "监控数据过期或缺失",
  invalid: "监控数据异常",
  cpu: "CPU 使用率高",
  memory: "内存使用率高",
  disk: "磁盘使用率高",
};

export function PlusAlertCenter() {
  const [data, setData] = useState<Snapshot | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const req = useRef(0);
  const inFlight = useRef(false);
  const refresh = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    const id = ++req.current;

    setBusy(true);
    try {
      const res = await Network.get<Snapshot>("/monitor/alerts/snapshot");

      if (id !== req.current) return;
      if (res.code !== 0 || !res.data || !Array.isArray(res.data.alerts)) {
        setData(null);
        setError(res.msg || "读取告警失败");

        return;
      }
      setData(res.data);
      setError("");
    } catch {
      if (id === req.current) {
        setData(null);
        setError("读取告警失败");
      }
    } finally {
      if (id === req.current) {
        inFlight.current = false;
        setBusy(false);
      }
    }
  }, []);

  useEffect(() => {
    void refresh();

    return () => {
      req.current++;
      inFlight.current = false;
    };
  }, [refresh]);
  useVisibleInterval(refresh, 30000);

  return (
    <section
      aria-label="节点告警总览"
      className="mb-6 rounded-2xl border border-default-200 bg-content1 p-4 sm:p-5"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="rounded-xl bg-primary/10 p-3 text-primary">
            <Activity className="h-5 w-5" />
          </span>
          <div>
            <h2 className="font-semibold text-foreground">节点告警总览</h2>
            <p className="text-xs text-default-500">
              实时快照 · 每 30 秒刷新 · 不自动调整转发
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
        <p className="mt-4 text-sm text-danger" role="alert">
          {error}
        </p>
      ) : !data ? (
        <p className="mt-4 text-sm text-default-500">读取监控数据中…</p>
      ) : (
        <>
          <div className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-4">
            {[
              { name: "全部节点", value: data.total },
              { name: "离线", value: data.offline },
              { name: "有效监控", value: data.fresh },
              { name: "缺失或异常", value: data.missing },
            ].map((x) => (
              <div key={x.name} className="rounded-xl bg-default-100 p-3">
                <div className="text-xs text-default-500">{x.name}</div>
                <div className="mt-1 text-2xl font-semibold tabular-nums">
                  {x.value}
                </div>
              </div>
            ))}
          </div>
          <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-default-500">
              快照时间：{new Date(data.at).toLocaleString("zh-CN")} · CPU ≥
              {data.thresholds?.cpu ?? 85}%，内存 ≥
              {data.thresholds?.memory ?? 85}%，磁盘 ≥
              {data.thresholds?.disk ?? 90}%，严重 ≥
              {data.thresholds?.critical ?? 95}%
            </p>
            <button
              aria-expanded={expanded}
              className="text-sm font-medium text-primary"
              type="button"
              onClick={() => setExpanded((v) => !v)}
            >
              {expanded ? "收起" : "展开"} {data.alerts.length} 条提示
            </button>
          </div>
          {expanded && (
            <div className="mt-3 max-h-96 space-y-2 overflow-auto">
              {data.alerts.length === 0 ? (
                <p className="text-sm text-default-500">
                  {data.total === 0
                    ? "尚未添加本地节点"
                    : "当前快照未发现阈值异常"}
                </p>
              ) : (
                data.alerts.map((a) => (
                  <div
                    key={`${a.nodeId}:${a.kind}`}
                    className="flex flex-wrap items-center gap-3 rounded-lg border border-default-200 p-3"
                  >
                    <AlertTriangle
                      className={`h-4 w-4 ${a.severity === "critical" ? "text-danger" : "text-warning"}`}
                    />
                    <div className="min-w-0 flex-1">
                      <p className="break-all text-sm font-medium">{a.name}</p>
                      <p className="text-xs text-default-500">
                        {labels[a.kind] || a.kind}
                      </p>
                    </div>
                    {a.value !== undefined && (
                      <span className="font-semibold tabular-nums">
                        {a.value.toFixed(1)}%
                      </span>
                    )}
                    <span
                      className={`text-xs ${a.severity === "critical" ? "text-danger" : "text-warning"}`}
                    >
                      {a.severity === "critical" ? "严重" : "警告"}
                    </span>
                  </div>
                ))
              )}
            </div>
          )}
        </>
      )}
    </section>
  );
}
