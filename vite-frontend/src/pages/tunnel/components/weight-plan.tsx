import type { TopologyMember } from "../topology";

import { useEffect, useRef, useState } from "react";

import {
  canPlanWeights,
  type WeightPlanResult,
  type WeightPolicy,
} from "../weight-plan";

import Network from "@/api/network";

type Node = { id: number; name: string; status: number };
const fmt = (n: number) =>
  n.toLocaleString("zh-CN", { maximumFractionDigits: 2 });
const btn =
  "rounded-lg border border-divider px-3 py-2 text-xs font-medium disabled:opacity-40";

export function WeightPlanner({
  members,
  nodes,
  disabled,
  onApply,
}: {
  members: TopologyMember[];
  nodes: Node[];
  disabled: boolean;
  onApply: (result: WeightPlanResult) => void;
}) {
  const [capacity, setCapacity] = useState<Record<number, string>>({});
  const [policy, setPolicy] = useState<WeightPolicy>("quota");
  const [result, setResult] = useState<WeightPlanResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [clock, setClock] = useState(Date.now());
  const generation = useRef(0);

  useEffect(() => {
    const timer = window.setInterval(() => setClock(Date.now()), 1000);

    return () => {
      window.clearInterval(timer);
      generation.current++;
    };
  }, []);
  if (!canPlanWeights(members)) return null;
  const online = members.every(
    (m) => nodes.find((n) => n.id === m.nodeId)?.status === 1,
  );
  const valid = members.every(
    (m) =>
      !!capacity[m.nodeId]?.trim() &&
      Number.isFinite(Number(capacity[m.nodeId])) &&
      Number(capacity[m.nodeId]) >= 0.1 &&
      Number(capacity[m.nodeId]) <= 100000,
  );
  const reset = () => {
    generation.current++;
    setResult(null);
    setBusy(false);
    setMessage("");
  };
  const preview = async () => {
    if (disabled || busy || !valid || !online) return;
    const current = ++generation.current;

    setBusy(true);
    setResult(null);
    setMessage("");
    try {
      const res = await Network.post<WeightPlanResult>(
        "/tunnel/weight-plan/preview",
        {
          policy,
          members: members.map((n) => ({
            nodeId: n.nodeId,
            capacityMbps: Number(capacity[n.nodeId]),
          })),
        },
      );

      if (generation.current !== current) return;
      if (res.code !== 0 || !res.data || !Array.isArray(res.data.rows)) {
        setMessage(res.msg || "读取失败");

        return;
      }
      setClock(Date.now());
      setResult(res.data);
    } catch {
      if (generation.current === current) setMessage("读取失败，请重试");
    } finally {
      if (generation.current === current) setBusy(false);
    }
  };
  const fresh =
    !!result && clock < result.expiresAt && clock >= result.at - 300000;

  return (
    <details className="rounded-xl border border-primary/25 bg-content2/30 p-3">
      <summary className="cursor-pointer text-sm font-semibold text-primary">
        智能权重推荐{" "}
        <span className="text-xs font-normal text-default-500">
          预览 · 不自动下发
        </span>
      </summary>
      <div className="mt-3 space-y-3">
        <p className="text-xs leading-relaxed text-default-600">
          读取节点成本规划（24小时内）及最新监控（120秒内）。带宽请填可用的独立双向容量中较小值。推荐仅用于已选加权组；已耗尽配额、离线、过载或数据不足时拒绝生成整组权重。
        </p>
        <label className="block text-xs">
          调度目标
          <select
            className="mt-1 w-full rounded-lg border border-divider bg-content1 p-2 text-sm"
            disabled={disabled}
            value={policy}
            onChange={(e) => {
              reset();
              setPolicy(e.target.value as WeightPolicy);
            }}
          >
            <option value="quota">剩余流量 + 可用带宽</option>
            <option value="reset">重置周期 + 可用带宽</option>
            <option value="balanced">剩余流量 + 资源 + 额外流量成本</option>
          </select>
        </label>
        <div className="grid gap-2 sm:grid-cols-2">
          {members.map((n) => (
            <label
              key={n.nodeId}
              className="rounded-lg border border-divider bg-content1 p-2 text-xs"
            >
              {nodes.find((x) => x.id === n.nodeId)?.name ??
                `节点 #${n.nodeId}`}{" "}
              · 可用带宽 (Mbps)
              <input
                className="mt-1 w-full rounded-md border border-divider bg-background p-2 text-sm"
                disabled={disabled}
                max="100000"
                min="0.1"
                step="any"
                type="number"
                value={capacity[n.nodeId] ?? ""}
                onChange={(e) => {
                  reset();
                  setCapacity((p) => ({ ...p, [n.nodeId]: e.target.value }));
                }}
              />
            </label>
          ))}
        </div>
        {!online && (
          <p className="text-xs text-warning">组内存在非在线节点，暂不推荐。</p>
        )}
        <button
          className="rounded-lg bg-primary px-3 py-2 text-sm font-medium text-primary-foreground disabled:opacity-40"
          disabled={disabled || busy || !valid || !online}
          type="button"
          onClick={() => void preview()}
        >
          {busy ? "读取中…" : "读取监控并计算权重"}
        </button>
        {message && (
          <p className="text-xs text-warning" role="status">
            {message}
          </p>
        )}
        {result && (
          <div className="space-y-2 rounded-xl border border-divider bg-content1 p-3">
            <div className="flex flex-wrap justify-between gap-2 text-xs">
              <b>{result.ready ? "推荐结果" : "需要人工处理"}</b>
              <span className="text-default-500">
                {new Date(result.at).toLocaleTimeString()} ·{" "}
                {fresh ? "预览有效" : "预览已过期"}
              </span>
            </div>
            {result.rows.map((r) => (
              <article
                key={r.nodeId}
                className="space-y-1.5 rounded-lg bg-content2/40 p-2 text-xs"
              >
                <div className="flex justify-between gap-2">
                  <b className="break-all">{r.name || `节点 #${r.nodeId}`}</b>
                  {result.ready && (
                    <b className="text-primary">
                      权重 {r.weight} · {fmt(r.share * 100)}%
                    </b>
                  )}
                </div>
                {r.problem ? (
                  <p className="text-warning">{r.problem}</p>
                ) : (
                  <>
                    <div className="grid grid-cols-2 gap-1 text-default-600">
                      <span>剩余 {fmt(r.remainingGB)} GB</span>
                      <span>距重置 {fmt(r.daysLeft)} 天</span>
                      <span>带宽余量 {fmt(r.headroomMbps)} M</span>
                      <span>
                        CPU {fmt(r.cpu)}% / 内存 {fmt(r.memory)}%
                      </span>
                      {r.extraCostPerGB !== undefined && (
                        <span>额外流量 {fmt(r.extraCostPerGB)} 元/GB</span>
                      )}
                    </div>
                    {result.ready && (
                      <div className="h-2 rounded-full bg-default-200">
                        <div
                          className="h-2 rounded-full bg-primary"
                          style={{
                            width: `${Math.max(0, Math.min(100, r.share * 100))}%`,
                          }}
                        />
                      </div>
                    )}
                  </>
                )}
              </article>
            ))}
            <p className="text-xs text-default-500">
              权重表示新连接的随机分配概率，不是流量比例。网卡速率可能含其他业务，成本仅为额外流量包单价；不会自动购买流量或停止超额线路。
            </p>
            <button
              className={btn}
              disabled={disabled || busy || !result.ready || !fresh || !online}
              type="button"
              onClick={() => {
                if (
                  Date.now() < result.expiresAt &&
                  window.confirm(
                    "将推荐权重填入当前草稿？保存隧道可能中断已有连接。",
                  )
                ) {
                  onApply(result);
                }
              }}
            >
              应用权重到草稿
            </button>
          </div>
        )}
      </div>
    </details>
  );
}
