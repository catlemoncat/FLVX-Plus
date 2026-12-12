import { useEffect, useState, useRef } from "react";
import { Activity, RefreshCw } from "lucide-react";

import Network from "@/api/network";
import { Card, CardBody } from "@/shadcn-bridge/heroui/card";

type Entry = {
  ip: string;
  state: "unknown" | "healthy" | "unhealthy";
  successes: number;
  failures: number;
  reachable: boolean;
  latencyMs: number;
  published: boolean;
};
type Status = {
  mode: "off" | "observe" | "active";
  name: string;
  port: number;
  checkedAt: number;
  dnsKnown: boolean;
  message: string;
  entries: Entry[];
};
const styles = {
  healthy: "text-success",
  unhealthy: "text-danger",
  unknown: "text-default-500",
};
const names = { healthy: "稳定健康", unhealthy: "连续故障", unknown: "观察中" };

export function DNSHealth() {
  const [expanded, setExpanded] = useState(false);
  const [status, setStatus] = useState<Status | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const sequence = useRef(0);
  const reload = async () => {
    const seq = ++sequence.current;

    setBusy(true);
    setError("");
    try {
      const r = await Network.post<Status>(
        "/tunnel/dns-health/status",
        {},
        { timeout: 10000 },
      );

      if (sequence.current !== seq) return;
      if (r.code === 0 && r.data && Array.isArray(r.data.entries)) {
        setStatus(r.data);
      } else {
        setError(r.transportError ? "主控连接失败" : r.msg || "状态读取失败");
      }
    } catch {
      if (sequence.current === seq) setError("状态读取失败");
    } finally {
      if (sequence.current === seq) setBusy(false);
    }
  };

  useEffect(() => {
    if (!expanded) return;
    void reload();
    const timer = window.setInterval(() => void reload(), 30000);

    return () => {
      window.clearInterval(timer);
      sequence.current++;
    };
  }, [expanded]);
  const stale = !!status?.checkedAt && Date.now() - status.checkedAt > 90000;
  const healthy =
    status?.entries.filter(
      (e) => e.state === "healthy" && e.reachable && e.successes >= 3,
    ).length ?? 0;

  return (
    <Card className="mb-6">
      <CardBody>
        <details onToggle={(e) => setExpanded(e.currentTarget.open)}>
          <summary className="flex cursor-pointer items-center gap-3 font-semibold">
            <Activity className="h-5 w-5 shrink-0 text-primary" />
            DNS 入口健康监控{" "}
            <span className="text-xs font-normal text-default-500">
              30 秒检查 · 可选
            </span>
          </summary>
          <div className="mt-4 space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <p className="text-sm text-default-600">
                  主控从自身网络探测固定公网入口的 TCP 端口，不检测
                  UDP、实际业务内容或客户运营商路径。默认关闭；只在环境变量中显式启用自动模式后才会管理专用子域名。
                </p>
              </div>
              <button
                className="flex items-center gap-2 rounded-lg border border-divider px-3 py-2 text-sm disabled:opacity-50"
                disabled={busy}
                type="button"
                onClick={() => void reload()}
              >
                <RefreshCw className="h-4 w-4" />
                {busy ? "读取中…" : "刷新状态"}
              </button>
            </div>
            {error && (
              <p className="text-sm text-danger" role="alert">
                {error}；以下旧数据不可作为当前状态。
              </p>
            )}
            {status && status.mode === "off" && (
              <div className="rounded-xl border border-divider bg-content2/40 p-4 text-sm">
                {status.message}
                。如已配置但未启用，请检查主控启动日志与环境变量。
              </div>
            )}
            {status && status.mode !== "off" && (
              <>
                <div className="grid gap-3 sm:grid-cols-3">
                  {[
                    [
                      "运行模式",
                      status.mode === "active" ? "自动管理" : "仅观察",
                    ],
                    ["稳定且当前可达", `${healthy} / ${status.entries.length}`],
                    ["共用 TCP 端口", String(status.port)],
                  ].map(([label, value]) => (
                    <div
                      key={label}
                      className="rounded-xl border border-divider bg-content2/30 p-3"
                    >
                      <div className="text-xs text-default-500">{label}</div>
                      <div className="mt-1 text-lg font-semibold">{value}</div>
                    </div>
                  ))}
                </div>
                <div className="rounded-xl border border-divider p-3">
                  <div className="font-medium break-all">{status.name}</div>
                  <p className="mt-1 text-sm text-default-600">
                    {status.message}
                  </p>
                  <p className="mt-1 text-xs text-default-500">
                    最近完成探测：
                    {status.checkedAt
                      ? new Date(status.checkedAt).toLocaleString()
                      : "尚未完成"}{" "}
                    {stale ? "（状态可能过期）" : ""}
                  </p>
                </div>
                <div className="grid gap-3 lg:grid-cols-2">
                  {status.entries.map((e) => (
                    <div
                      key={e.ip}
                      className="space-y-2 rounded-xl border border-divider p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="break-all font-medium">{e.ip}</span>
                        <span
                          className={"text-xs font-semibold " + styles[e.state]}
                        >
                          {names[e.state]}
                        </span>
                      </div>
                      <div className="grid grid-cols-2 gap-2 text-xs text-default-600">
                        <span>
                          最近探测：
                          {!status.checkedAt
                            ? "未知"
                            : e.reachable
                              ? `${e.latencyMs} ms`
                              : "失败"}
                        </span>
                        <span>
                          DNS：
                          {!status.dnsKnown || stale || error
                            ? "待核对"
                            : e.published
                              ? "已存在"
                              : "未发布"}
                        </span>
                        <span>连续成功：{e.successes}/3</span>
                        <span>连续失败：{e.failures}/3</span>
                      </div>
                      <div className="h-1.5 overflow-hidden rounded-full bg-content2">
                        <div
                          className={
                            "h-full rounded-full " +
                            (e.failures ? "bg-danger" : "bg-success")
                          }
                          style={{
                            width: `${(Math.max(e.successes, e.failures) / 3) * 100}%`,
                          }}
                        />
                      </div>
                    </div>
                  ))}
                </div>
                <p className="text-xs text-default-500">
                  连续 3
                  次确认状态，每轮最多调整一条记录。保留最后一个同地址族解析；DNS
                  缓存和现有 TCP 长连接不随权威解析瞬时切换。
                </p>
              </>
            )}
          </div>
        </details>
      </CardBody>
    </Card>
  );
}
