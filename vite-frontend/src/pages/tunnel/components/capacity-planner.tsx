import { useState } from "react";
import { Activity, ArrowDown, Server } from "lucide-react";

import {
  buildStages,
  estimateCapacity,
  type CapacityTunnel,
  type BandwidthInputs,
} from "../capacity";

import { Card, CardBody } from "@/shadcn-bridge/heroui/card";

interface PlannerNode {
  id: number;
  name: string;
  status: number;
}
const fmt = (n: number) =>
  n.toLocaleString("zh-CN", { maximumFractionDigits: 2 });

export function CapacityPlanner({
  tunnels,
  nodes,
}: {
  tunnels: CapacityTunnel[];
  nodes: PlannerNode[];
}) {
  const [selected, setSelected] = useState("");
  const [inputs, setInputs] = useState<BandwidthInputs>({});
  const [destination, setDestination] = useState("");
  const tunnel = tunnels.find((t) => String(t.id) === selected);
  const stages = tunnel ? buildStages(tunnel) : [];
  const result = estimateCapacity(stages, inputs, destination);

  return (
    <Card className="mb-6">
      <CardBody>
        <details>
          <summary className="flex cursor-pointer items-center gap-3 font-semibold text-foreground">
            <Activity
              aria-hidden="true"
              className="w-5 h-5 text-primary shrink-0"
            />
            链路容量规划{" "}
            <span className="text-xs font-normal text-default-500">
              只读 · 不下发配置
            </span>
          </summary>
          <div className="mt-4 space-y-4">
            <p className="text-sm text-default-600">
              从现有隧道读取节点结构，手动填写同一方向的可用带宽，估算理想并发容量。数据仅保存在当前页面。
            </p>
            <label className="block text-sm font-medium">
              选择已有隧道
              <select
                className="mt-2 block w-full max-w-lg rounded-lg border border-divider bg-content1 p-2.5 text-foreground"
                value={selected}
                onChange={(e) => {
                  setSelected(e.target.value);
                  setInputs({});
                  setDestination("");
                }}
              >
                <option value="">请选择</option>
                {tunnels.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name} (#{t.id})
                  </option>
                ))}
              </select>
            </label>
            {tunnel && (
              <>
                <div className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
                  <div className="space-y-2 min-w-0">
                    {stages.map((stage, index) => (
                      <div key={`${stage.label}-${index}`}>
                        {index > 0 && (
                          <ArrowDown
                            aria-hidden="true"
                            className="mx-auto mb-2 w-4 h-4 text-default-500"
                          />
                        )}
                        <section className="rounded-xl border border-divider bg-content1 p-3">
                          <div className="flex items-center justify-between gap-2 mb-3">
                            <h3 className="text-sm font-semibold">
                              {stage.label} · {stage.members.length} 台
                            </h3>
                            <span className="text-sm text-primary font-semibold">
                              {result.capacities[index].capacity === null
                                ? "待填写"
                                : `${fmt(result.capacities[index].capacity!)} Mbps`}
                            </span>
                          </div>
                          {!stage.members.length && (
                            <p className="text-sm text-warning">
                              未配置节点，无法估算
                            </p>
                          )}
                          <div className="grid gap-2 sm:grid-cols-2">
                            {stage.members.map((member) => {
                              const node = nodes.find(
                                (n) => n.id === member.nodeId,
                              );

                              return (
                                <label
                                  key={member.nodeId}
                                  className="rounded-lg border border-divider p-3 min-w-0"
                                >
                                  <span className="flex items-center gap-2 text-sm font-medium">
                                    <Server
                                      aria-hidden="true"
                                      className="w-4 h-4 shrink-0 text-primary"
                                    />
                                    <span className="break-all">
                                      {node?.name ?? `节点 #${member.nodeId}`}
                                    </span>
                                  </span>
                                  <span className="block text-xs text-default-500 mt-1">
                                    {node
                                      ? node.status === 1
                                        ? "面板状态：在线"
                                        : "面板状态：非在线"
                                      : "状态未知"}{" "}
                                    · {member.strategy || "默认策略"}
                                  </span>
                                  <span className="block text-xs text-default-600 mt-2">
                                    可用带宽 (Mbps)
                                  </span>
                                  <input
                                    className="mt-1 w-full rounded-md border border-divider bg-background p-2 text-foreground"
                                    max="1000000"
                                    min="0"
                                    placeholder="未知 / 离线填 0"
                                    step="any"
                                    type="number"
                                    value={inputs[member.nodeId] ?? ""}
                                    onChange={(e) =>
                                      setInputs((prev) => ({
                                        ...prev,
                                        [member.nodeId]: e.target.value,
                                      }))
                                    }
                                  />
                                </label>
                              );
                            })}
                          </div>
                        </section>
                      </div>
                    ))}
                    <ArrowDown
                      aria-hidden="true"
                      className="mx-auto w-4 h-4 text-default-500"
                    />
                    <label className="block rounded-xl border border-divider bg-content1 p-3 text-sm font-semibold">
                      最终目标可用带宽 (Mbps)
                      <input
                        className="mt-2 block w-full rounded-md border border-divider bg-background p-2 text-foreground"
                        max="1000000"
                        min="0"
                        placeholder="请填写"
                        step="any"
                        type="number"
                        value={destination}
                        onChange={(e) => setDestination(e.target.value)}
                      />
                    </label>
                  </div>
                  <section
                    aria-live="polite"
                    className="rounded-xl border border-divider bg-background p-4 self-start space-y-4"
                  >
                    <div className="text-sm text-default-600">
                      理论并发容量上限
                    </div>
                    <div className="text-3xl font-bold text-primary break-words">
                      {result.limit === null
                        ? "待填写"
                        : `${fmt(result.limit)} Mbps`}
                    </div>
                    {result.limit !== null && (
                      <p className="text-sm">
                        瓶颈：{result.bottlenecks.join("、")}
                      </p>
                    )}
                    <div className="rounded-lg border border-divider bg-content1 p-3">
                      <div className="text-xs text-default-600">
                        单条路径理论上限（非聚合）
                      </div>
                      <div className="mt-1 text-xl font-semibold">
                        {result.singlePathLimit === null
                          ? "待填写"
                          : `${fmt(result.singlePathLimit)} Mbps`}
                      </div>
                      <p className="mt-1 text-xs text-default-500">
                        各跳取最高节点带宽，再取最小值。仅是理想可达路径上限，实际连接可能选到较慢节点。
                      </p>
                    </div>
                    {result.capacities.map((c) => (
                      <div
                        key={c.label}
                        className="flex justify-between gap-2 text-sm"
                      >
                        <span>{c.label}</span>
                        <span className="font-medium">
                          {c.capacity === null ? "—" : `${fmt(c.capacity)} M`}
                        </span>
                      </div>
                    ))}
                    {result.sharedNode && (
                      <p className="text-sm text-warning">
                        同一节点出现在多跳；共享网口或其他共用资源可能进一步降低上限。
                      </p>
                    )}
                    <p className="text-xs text-default-600 leading-relaxed">
                      这是各跳独立并联、所有线路可同时利用时的乐观上限。主备、最优出口、单连接、DNS
                      缓存、共享带宽、协议开销均可能使实测值更低。不会自动配置负载均衡或修改节点。
                    </p>
                  </section>
                </div>
              </>
            )}
          </div>
        </details>
      </CardBody>
    </Card>
  );
}
