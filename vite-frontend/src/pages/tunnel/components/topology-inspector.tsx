import { useMemo, useState } from "react";
import { X } from "lucide-react";

import {
  strategyText,
  type TopologyMember,
  type TopologyStage,
} from "../topology";

export type DisplayNode = { id: number; name: string; status: number };

export const endpoint = (ip?: string, port?: number) =>
  ip ? `${ip.includes(":") ? `[${ip}]` : ip}${port ? `:${port}` : ""}` : "—";

const panel =
  "rounded-xl border border-divider bg-content1 p-3 text-xs text-foreground";
const closeBtn =
  "flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-default-500 hover:bg-content2 hover:text-foreground focus-visible:outline-2 focus-visible:outline-primary";

/** Node picker for one stage. Mirrors the original form's Select: offline nodes and nodes used by another stage are disabled. */
export function NodePicker({
  stageLabel,
  nodes,
  usage,
  disabled,
  onPick,
  onClose,
}: {
  stageLabel: string;
  nodes: DisplayNode[];
  usage: Map<number, string>;
  disabled: boolean;
  onPick: (nodeId: number) => void;
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  const list = useMemo(() => {
    const q = query.trim().toLowerCase();

    return q
      ? nodes.filter(
          (n) => n.name.toLowerCase().includes(q) || String(n.id).includes(q),
        )
      : nodes;
  }, [nodes, query]);

  return (
    <section aria-label={`添加节点到${stageLabel}`} className={panel}>
      <div className="flex items-center gap-2">
        <h5 className="min-w-0 flex-1 truncate text-sm font-semibold">
          添加节点到 {stageLabel}
        </h5>
        <button
          aria-label="关闭节点选择"
          className={closeBtn}
          type="button"
          onClick={onClose}
        >
          <X size={14} />
        </button>
      </div>
      <input
        aria-label="搜索节点"
        className="mt-2 h-8 w-full rounded-md border border-divider bg-content2/40 px-2.5 text-xs text-foreground outline-none placeholder:text-default-400 focus:border-primary"
        placeholder="按名称或 ID 搜索"
        type="search"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") e.preventDefault(); // never submit the surrounding tunnel form
        }}
      />
      <div className="mt-2 grid max-h-60 gap-1.5 overflow-y-auto sm:grid-cols-2">
        {list.map((node) => {
          const usedBy = usage.get(node.id);
          const offline = node.status !== 1;
          const blocked = disabled || !!usedBy || offline;

          return (
            <button
              key={node.id}
              className="flex min-w-0 items-center gap-2 rounded-lg border border-divider bg-content2/30 px-2.5 py-2 text-left hover:border-primary/50 hover:bg-primary/5 focus-visible:outline-2 focus-visible:outline-primary disabled:cursor-not-allowed disabled:opacity-45 disabled:hover:border-divider disabled:hover:bg-content2/30"
              disabled={blocked}
              title={
                usedBy
                  ? `已在${usedBy}`
                  : offline
                    ? "离线节点不可新增"
                    : `添加到${stageLabel}`
              }
              type="button"
              onClick={() => onPick(node.id)}
            >
              <span
                aria-hidden="true"
                className={`h-2 w-2 shrink-0 rounded-full ${offline ? "bg-default-400" : "bg-success"}`}
              />
              <span className="min-w-0 flex-1 truncate font-medium">
                {node.name}
              </span>
              <span className="shrink-0 font-mono text-[11px] text-default-500">
                #{node.id}
              </span>
              {usedBy ? (
                <span className="shrink-0 rounded-full bg-primary/10 px-1.5 py-px text-[10px] text-primary">
                  {usedBy}
                </span>
              ) : offline ? (
                <span className="shrink-0 rounded-full bg-content2 px-1.5 py-px text-[10px] text-default-500">
                  离线
                </span>
              ) : null}
            </button>
          );
        })}
        {!list.length && (
          <p className="col-span-full py-3 text-center text-default-500">
            没有匹配的节点
          </p>
        )}
      </div>
    </section>
  );
}

/** Read-only details of one member. Protocol, strategy, weights, connect IP and NAT stay editable in the form below. */
export function MemberInspector({
  member,
  node,
  stage,
  order,
  onClose,
}: {
  member: TopologyMember;
  node?: DisplayNode;
  stage: TopologyStage<TopologyMember>;
  order: { index: number; total: number };
  onClose: () => void;
}) {
  const nat = !!(member.dialIp || member.dialPort || member.listenIp);
  const entry = stage.role === "entry";
  const rows: [string, string][] = [
    ["阶段", stage.label],
    [
      "面板状态",
      node ? (node.status === 1 ? "面板在线" : "面板非在线") : "状态未知",
    ],
  ];

  if (entry) {
    rows.push(["说明", "独立入口 · 不代表 DNS 已发布"]);
  } else {
    rows.push(["组内顺序", `${order.index + 1} / ${order.total}`]);
    rows.push([
      "协议",
      member.protocol ? member.protocol.toUpperCase() : "默认",
    ]);
    rows.push(["组策略", strategyText(stage.members)]);
    if (member.strategy?.startsWith("w:"))
      rows.push(["权重", member.strategy.slice(2)]);
    if (!nat && member.connectIp) rows.push(["连接 IP", member.connectIp]);
    if (nat) {
      rows.push(["NAT 拨号", endpoint(member.dialIp, member.dialPort)]);
      rows.push(["NAT 监听", endpoint(member.listenIp, member.port)]);
    }
  }

  return (
    <section aria-label={`节点 ${member.nodeId} 详情`} className={panel}>
      <div className="flex items-center gap-2">
        <span
          aria-hidden="true"
          className={`h-2 w-2 shrink-0 rounded-full ${node?.status === 1 ? "bg-success" : "bg-default-400"}`}
        />
        <h5 className="min-w-0 flex-1 truncate text-sm font-semibold">
          {node?.name ?? `节点 #${member.nodeId}`}
        </h5>
        <span className="shrink-0 font-mono text-[11px] text-default-500">
          #{member.nodeId}
        </span>
        <button
          aria-label="关闭节点详情"
          className={closeBtn}
          type="button"
          onClick={onClose}
        >
          <X size={14} />
        </button>
      </div>
      <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        {rows.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-default-500">{k}</dt>
            <dd className="min-w-0 break-all font-medium">{v}</dd>
          </div>
        ))}
      </dl>
      {!entry && (
        <p className="mt-2 text-[11px] leading-relaxed text-default-500">
          协议、策略、权重、连接 IP 与 NAT 映射请在下方原表单对应分组中修改；
          {stage.members.length > 1
            ? "主备策略下组内顺序决定优先级，可用卡片上的 ↑/↓ 或拖动调整。"
            : ""}
        </p>
      )}
    </section>
  );
}
