import {
  useEffect,
  useId,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from "react";
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Globe,
  GripVertical,
  Plus,
  Server,
  X,
} from "lucide-react";

import {
  applyTopologyMove,
  sameStage,
  strategyText,
  topologyNodeUsage,
  topologySignature,
  topologyStageMembers,
  topologyStages,
  topologyWarnings,
  type TopologyDraft,
  type TopologyMember,
  type TopologyMove,
  type TopologyStage,
  type TopologyStageRef,
} from "../topology";

import {
  MemberInspector,
  NodePicker,
  type DisplayNode,
} from "./topology-inspector";

/* ---- Canvas geometry (content coordinates, px) ---- */
const PAD = 20; // canvas padding
const COL_W = 212; // stage column width
const GAP = 76; // gap between columns (connectors live here)
const HEAD_H = 70; // column header height
const INSET = 10; // card inset inside a column
const CARD_W = COL_W - INSET * 2;
const CARD_H = 104;
const CARD_GAP = 10;
const ADD_H = 34;
const TARGET_W = 150;
const TARGET_H = 64;
const colX = (p: number) => PAD + p * (COL_W + GAP);
const rowY = (j: number) => HEAD_H + j * (CARD_H + CARD_GAP); // relative to the column top

type Box = { x: number; y: number; w: number; h: number; real: boolean };
type Payload =
  | {
      kind: "member";
      nodeId: number;
      stage: TopologyStageRef;
      pos: number;
      index: number;
    }
  | { kind: "hop"; index: number; pos: number };
type Resolved = {
  over: number | null;
  slot: number | null;
  action: TopologyMove | null;
  reason?: string;
};
type DragState = Resolved & { payload: Payload; x: number; y: number };

const curve = (a: Box, b: Box) => {
  const x1 = a.x + a.w,
    y1 = a.y + a.h / 2,
    x2 = b.x,
    y2 = b.y + b.h / 2;
  const dx = Math.max(20, (x2 - x1) * 0.5);

  return `M${x1},${y1} C${x1 + dx},${y1} ${x2 - dx},${y2} ${x2},${y2}`;
};
const refOf = (s: TopologyStage<TopologyMember>): TopologyStageRef => ({
  role: s.role,
  index: s.index,
});

const iconBtn =
  "flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-white/10 hover:text-white focus-visible:outline-2 focus-visible:outline-cyan-400 disabled:pointer-events-none disabled:opacity-25";
const control =
  "inline-flex items-center gap-1 rounded-md border border-divider bg-content1 px-2 py-1 text-xs text-foreground hover:bg-content2 focus-visible:outline-2 focus-visible:outline-primary disabled:opacity-40";

/** Visual (canvas-style) topology editor. Changes are drafts until the original form is submitted. */
export function TopologyEditor<D extends TopologyDraft>({
  draft,
  nodes,
  disabled = false,
  onMove,
}: {
  draft: D;
  nodes: DisplayNode[];
  disabled?: boolean;
  onMove: (action: TopologyMove, signature: string) => void;
}) {
  const stages = topologyStages(draft) as TopologyStage<TopologyMember>[];
  const signature = topologySignature(draft);
  const warnings = topologyWarnings(draft);
  const usage = topologyNodeUsage(draft);
  const hopCount = draft.chainNodes?.length ?? 0;
  const isTunnel = draft.type === 2;
  const byId = new Map(nodes.map((n) => [n.id, n]));
  const markerId = `flvx-topo-arrow-${useId().replace(/[^a-zA-Z0-9_-]/g, "")}`;

  const [selected, setSelected] = useState<number | null>(null);
  const [picker, setPicker] = useState<TopologyStageRef | null>(null);
  const [drag, setDrag] = useState<DragState | null>(null);
  const innerRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const cleanupRef = useRef<(() => void) | null>(null);
  const suppressClick = useRef(false);

  const valid = (action: TopologyMove) =>
    applyTopologyMove(draft, action) !== draft;
  const move = (action: TopologyMove) => {
    if (!disabled && valid(action)) onMove(action, signature);
  };
  const online = (nodeId: number) => byId.get(nodeId)?.status === 1;

  /* ---- layout ---- */
  const cols = stages.map((stage, p) => {
    const real = stage.members.filter((m) => m.nodeId > 0);
    const height =
      HEAD_H +
      (real.length ? real.length * (CARD_H + CARD_GAP) + ADD_H : CARD_H) +
      INSET;
    const anchors: Box[] = real.length
      ? real.map((_, j) => ({
          x: colX(p) + INSET,
          y: PAD + rowY(j),
          w: CARD_W,
          h: CARD_H,
          real: true,
        }))
      : [
          {
            x: colX(p) + INSET,
            y: PAD + HEAD_H,
            w: CARD_W,
            h: CARD_H,
            real: false,
          },
        ];

    return {
      stage,
      real,
      height,
      anchors,
      orderable:
        stage.role !== "entry" &&
        real.length > 1 &&
        real.length === stage.members.length,
    };
  });
  const colH = Math.max(HEAD_H + CARD_H + INSET, ...cols.map((c) => c.height));
  const targetBox: Box = {
    x: colX(stages.length),
    y: PAD + HEAD_H + CARD_H / 2 - TARGET_H / 2,
    w: TARGET_W,
    h: TARGET_H,
    real: true,
  };
  const width = targetBox.x + TARGET_W + PAD;
  const height = colH + PAD * 2;
  const edges: { key: string; d: string; real: boolean }[] = [];

  cols.forEach((c, p) => {
    const next = p + 1 < cols.length ? cols[p + 1].anchors : [targetBox];

    c.anchors.forEach((a, i) =>
      next.forEach((b, j) =>
        edges.push({
          key: `${p}-${i}-${j}`,
          d: curve(a, b),
          real: a.real && b.real,
        }),
      ),
    );
  });

  /* ---- drag & drop (pointer events: mouse anywhere on a card, touch/pen via the grip) ---- */
  const resolve = (payload: Payload, x: number, y: number): Resolved => {
    const over = stages.findIndex(
      (_, p) => x >= colX(p) - GAP / 2 && x < colX(p) + COL_W + GAP / 2,
    );

    if (over < 0) return { over: null, slot: null, action: null };
    const stage = stages[over];
    const role = stage.role;

    if (payload.kind === "hop") {
      if (role !== "chain" || stage.index === payload.index)
        return { over, slot: null, action: null };
      const action: TopologyMove = {
        kind: "hop",
        from: payload.index,
        to: stage.index,
      };

      return valid(action)
        ? { over, slot: null, action }
        : { over, slot: null, action: null, reason: "无法放到此处" };
    }
    if (over === payload.pos) {
      if (role === "entry" || !cols[over].orderable)
        return { over, slot: null, action: null };
      const n = cols[over].real.length;
      const slot = Math.min(
        n - 1,
        Math.max(
          0,
          Math.round((y - PAD - HEAD_H - CARD_H / 2) / (CARD_H + CARD_GAP)),
        ),
      );

      if (slot === payload.index) return { over, slot: null, action: null };

      return {
        over,
        slot,
        action: {
          kind: "member",
          role,
          index: stage.index,
          from: payload.index,
          to: slot,
        },
      };
    }
    if (!online(payload.nodeId))
      return {
        over,
        slot: null,
        action: null,
        reason: "离线节点不能移到其他阶段",
      };
    const action: TopologyMove = {
      kind: "transfer",
      from: payload.stage,
      to: refOf(stage),
      nodeId: payload.nodeId,
    };

    return valid(action)
      ? { over, slot: null, action }
      : { over, slot: null, action: null, reason: "无法放到此处" };
  };
  // Latest-render closures for window listeners that outlive a render.
  const live = useRef({ resolve, move });

  live.current = { resolve, move };
  useEffect(() => () => cleanupRef.current?.(), []);
  useEffect(() => {
    if (disabled) cleanupRef.current?.();
  }, [disabled]);

  const beginDrag = (
    e: ReactPointerEvent<HTMLElement>,
    payload: Payload,
    originX: number,
    originY: number,
  ) => {
    if (disabled || e.button !== 0) return;
    const target = e.target as HTMLElement;

    if (target.closest("[data-nodrag]")) return;
    if (e.pointerType !== "mouse" && !target.closest("[data-grip]")) return;
    const inner = innerRef.current;

    if (!inner) return;
    cleanupRef.current?.();
    const pointerId = e.pointerId,
      startX = e.clientX,
      startY = e.clientY;
    const local = (cx: number, cy: number) => {
      const r = inner.getBoundingClientRect();

      return { x: cx - r.left, y: cy - r.top };
    };
    const p0 = local(startX, startY);
    const ox = p0.x - originX,
      oy = p0.y - originY;
    let started = false;
    let last: Resolved | null = null;

    const update = (ev: PointerEvent) => {
      const { x, y } = local(ev.clientX, ev.clientY);

      last = live.current.resolve(payload, x, y);
      setDrag({ ...last, payload, x: x - ox, y: y - oy });
    };
    const onMovePtr = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return;
      if (!started) {
        if (Math.hypot(ev.clientX - startX, ev.clientY - startY) < 5) return;
        started = true;
      }
      const s = scrollRef.current;

      if (s) {
        const r = s.getBoundingClientRect();

        if (ev.clientX < r.left + 40) s.scrollLeft -= 14;
        else if (ev.clientX > r.right - 40) s.scrollLeft += 14;
      }
      update(ev);
    };
    const finish = (ev: PointerEvent | null) => {
      cleanup();
      if (!started) return;
      suppressClick.current = true;
      window.setTimeout(() => (suppressClick.current = false), 0);
      if (ev) update(ev);
      const action = ev ? (last as Resolved | null)?.action : null;

      setDrag(null);
      if (action) live.current.move(action);
    };
    const onUp = (ev: PointerEvent) => ev.pointerId === pointerId && finish(ev);
    const onCancel = (ev: PointerEvent) =>
      ev.pointerId === pointerId && finish(null);
    const onKey = (ev: KeyboardEvent) => ev.key === "Escape" && finish(null);
    const cleanup = () => {
      window.removeEventListener("pointermove", onMovePtr);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onCancel);
      window.removeEventListener("keydown", onKey);
      cleanupRef.current = null;
      setDrag(null);
    };

    window.addEventListener("pointermove", onMovePtr);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onCancel);
    window.addEventListener("keydown", onKey);
    cleanupRef.current = cleanup;
  };

  /* ---- selection / picker ---- */
  const selectedInfo = (() => {
    if (selected == null) return null;
    for (const stage of stages) {
      const index = stage.members.findIndex((m) => m.nodeId === selected);

      if (index >= 0)
        return {
          stage,
          member: stage.members[index],
          index,
          total: stage.members.filter((m) => m.nodeId > 0).length,
        };
    }

    return null;
  })();
  const pickerStage =
    picker && topologyStageMembers(draft, picker)
      ? stages.find((s) => sameStage(refOf(s), picker))
      : undefined;
  const openPicker = (ref: TopologyStageRef) => {
    setSelected(null);
    setPicker(ref);
  };
  const select = (nodeId: number) => {
    if (suppressClick.current) return;
    setPicker(null);
    setSelected((cur) => (cur === nodeId ? null : nodeId));
  };

  /* ---- render helpers ---- */
  const cardFace = (
    member: TopologyMember,
    stage: TopologyStage<TopologyMember>,
    showGrip: boolean,
  ) => {
    const node = byId.get(member.nodeId);
    const status = node ? (node.status === 1 ? "on" : "off") : "unknown";
    const nat = !!(member.dialIp || member.dialPort || member.listenIp);
    const accent =
      status === "on"
        ? "bg-cyan-400 shadow-[0_0_12px_rgba(34,211,238,0.8)]"
        : status === "off"
          ? "bg-rose-500 shadow-[0_0_12px_rgba(244,63,94,0.7)]"
          : "bg-slate-500";
    const chips: ReactNode[] = [];

    if (stage.role === "entry")
      chips.push(
        <span
          key="r"
          className="rounded-md bg-cyan-400/10 px-1.5 py-px text-[10px] text-cyan-200"
        >
          入口
        </span>,
      );
    if (member.protocol)
      chips.push(
        <span
          key="p"
          className="rounded-md bg-cyan-400/10 px-1.5 py-px font-mono text-[10px] text-cyan-200"
        >
          {member.protocol.toUpperCase()}
        </span>,
      );
    if (member.strategy?.startsWith("w:"))
      chips.push(
        <span
          key="w"
          className="rounded-md bg-violet-400/10 px-1.5 py-px text-[10px] text-violet-200"
        >
          权重 {member.strategy.slice(2)}
        </span>,
      );
    if (nat)
      chips.push(
        <span
          key="n"
          className="rounded-md bg-amber-400/10 px-1.5 py-px text-[10px] text-amber-200"
        >
          NAT
        </span>,
      );
    else if (member.connectIp)
      chips.push(
        <span
          key="c"
          className="truncate rounded-md bg-slate-500/15 px-1.5 py-px font-mono text-[10px] text-slate-300"
        >
          {member.connectIp}
        </span>,
      );

    return (
      <>
        <span
          aria-hidden="true"
          className={`absolute bottom-3 left-0 top-3 w-[3px] rounded-r-full ${accent}`}
        />
        <div className="flex items-center gap-2 pl-3.5 pr-1.5 pt-2.5">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-cyan-400/10 text-cyan-300">
            <Server size={14} />
          </span>
          <span className="min-w-0 flex-1 text-left">
            <span className="block truncate text-[13px] font-semibold text-white">
              {node?.name ?? `节点 #${member.nodeId}`}
            </span>
            <span className="flex items-center gap-1 font-mono text-[10.5px] text-slate-500">
              #{member.nodeId}
              <span
                className={`ml-1 h-1.5 w-1.5 rounded-full ${status === "on" ? "bg-emerald-400" : status === "off" ? "bg-rose-400" : "bg-slate-500"}`}
              />
              <span
                className={
                  status === "on"
                    ? "text-emerald-300"
                    : status === "off"
                      ? "text-rose-300"
                      : "text-slate-400"
                }
              >
                {status === "on" ? "在线" : status === "off" ? "离线" : "未知"}
              </span>
            </span>
          </span>
          {showGrip ? (
            <GripVertical className="shrink-0 text-slate-500" size={14} />
          ) : (
            <span className="w-6 shrink-0" />
          )}
        </div>
        <div className="mt-1.5 flex h-[18px] items-center gap-1 overflow-hidden pl-3.5 pr-2">
          {chips}
        </div>
      </>
    );
  };

  const dragPayload = drag?.payload;

  return (
    <details className="rounded-2xl border border-divider bg-content2/30 p-3 sm:p-4">
      <summary className="cursor-pointer font-semibold text-foreground">
        可视化拓扑{" "}
        <span className="text-xs font-normal text-default-500">
          编辑草稿 · 不直接下发
        </span>
      </summary>
      <div className="mt-3 space-y-3">
        <p className="text-xs leading-relaxed text-default-600">
          拖动节点卡片到其他列可调整所在阶段，在同一列内拖动可调整组内顺序（影响主备优先级）；触屏请按住卡片右上角的手柄拖动，也可使用卡片上的
          ←/→/↑/↓
          按钮。点击「添加节点」或列间的「+」增加节点与中转。协议、策略、权重及映射仍在下方原表单设置。保存前不修改在线规则；更新可能中断已有连接。
        </p>
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="rounded-full bg-primary/10 px-2.5 py-1 text-primary">
            {stages.length} 个节点组
          </span>
          <span className="rounded-full bg-content1 px-2.5 py-1">
            {stages.reduce(
              (sum, s) => sum + s.members.filter((n) => n.nodeId > 0).length,
              0,
            )}{" "}
            个节点位置
          </span>
          <span className="rounded-full bg-content1 px-2.5 py-1">
            {isTunnel ? "隧道转发" : "端口转发"}
          </span>
          {isTunnel && (
            <button
              className={`${control} ml-auto`}
              disabled={disabled}
              type="button"
              onClick={() => move({ kind: "addHop", at: hopCount })}
            >
              <Plus size={12} /> 添加中转
            </button>
          )}
        </div>

        {/* Canvas: always dark regardless of app theme. */}
        <div className="overflow-hidden rounded-[14px] border border-[#1c2b40] bg-[#0a111c]">
          <div
            ref={scrollRef}
            className="overflow-x-auto overflow-y-hidden overscroll-x-contain [scrollbar-color:#24384f_transparent]"
            style={{
              backgroundImage:
                "radial-gradient(rgba(148,163,184,0.16) 1.1px, transparent 1.1px)",
              backgroundSize: "24px 24px",
            }}
          >
            <div
              ref={innerRef}
              aria-label="隧道拓扑"
              className={`relative select-none ${drag ? "cursor-grabbing" : ""}`}
              role="group"
              style={{ width, height }}
            >
              <svg
                aria-hidden="true"
                className="pointer-events-none absolute left-0 top-0"
                height={height}
                width={width}
              >
                <defs>
                  <style>{`@keyframes flvx-topo-flow{to{stroke-dashoffset:-24}}.flvx-topo-edge{animation:flvx-topo-flow 1.4s linear infinite}@media (prefers-reduced-motion:reduce){.flvx-topo-edge{animation:none}}`}</style>
                  <marker
                    id={markerId}
                    markerHeight="9"
                    markerUnits="userSpaceOnUse"
                    markerWidth="9"
                    orient="auto"
                    refX="7"
                    refY="4"
                    viewBox="0 0 8 8"
                  >
                    <path d="M0,0 L8,4 L0,8 z" fill="#22d3ee" />
                  </marker>
                </defs>
                {edges.map((e) =>
                  e.real ? (
                    <path
                      key={e.key}
                      className="flvx-topo-edge"
                      d={e.d}
                      fill="none"
                      markerEnd={`url(#${markerId})`}
                      stroke="#22d3ee"
                      strokeDasharray="7 5"
                      strokeLinecap="round"
                      strokeOpacity={0.8}
                      strokeWidth={1.6}
                    />
                  ) : (
                    <path
                      key={e.key}
                      d={e.d}
                      fill="none"
                      stroke="#475569"
                      strokeDasharray="3 7"
                      strokeLinecap="round"
                      strokeWidth={1.4}
                    />
                  ),
                )}
              </svg>

              {/* Insert-relay buttons between stages (tunnel forwarding only). */}
              {isTunnel &&
                stages.slice(0, -1).map((s, p) => (
                  <button
                    key={`ins-${p}`}
                    aria-label={`在${s.label}与${stages[p + 1].label}之间插入中转`}
                    className="absolute z-10 flex h-6 w-6 -translate-x-1/2 items-center justify-center rounded-full border border-[#2a3b52] bg-[#0f1a29] text-slate-400 shadow-lg transition-colors hover:border-cyan-400/60 hover:text-cyan-300 focus-visible:outline-2 focus-visible:outline-cyan-400 disabled:opacity-30"
                    disabled={disabled}
                    style={{ left: colX(p) + COL_W + GAP / 2, top: PAD + 18 }}
                    title="在此插入中转"
                    type="button"
                    onClick={() => move({ kind: "addHop", at: p })}
                  >
                    <Plus size={13} />
                  </button>
                ))}

              {cols.map(({ stage, real, orderable }, p) => {
                const ref = refOf(stage);
                const isHop = stage.role === "chain";
                const isOver = drag?.over === p;
                const isSource = dragPayload?.pos === p;
                const hopDragging = dragPayload?.kind === "hop" && isSource;
                const ring = isOver
                  ? drag?.action
                    ? "border-cyan-400/60 bg-cyan-400/[0.05]"
                    : !isSource
                      ? "border-rose-400/45 bg-rose-500/[0.04]"
                      : "border-white/[0.08] bg-white/[0.02]"
                  : "border-white/[0.06] bg-white/[0.015]";
                const sub =
                  stage.role === "entry"
                    ? "独立入口 · 不代表 DNS 已发布"
                    : strategyText(stage.members);
                const hopOrigin = { x: colX(p), y: PAD };

                return (
                  <section
                    key={`${stage.role}-${stage.index}`}
                    aria-label={stage.label}
                    className={`absolute rounded-[12px] border transition-colors ${ring} ${hopDragging ? "opacity-40" : ""}`}
                    style={{
                      left: colX(p),
                      top: PAD,
                      width: COL_W,
                      height: colH,
                    }}
                  >
                    {/* header */}
                    <div
                      className="flex h-[70px] flex-col justify-center gap-1 border-b border-white/[0.05] px-2.5"
                      onPointerDown={
                        isHop && hopCount > 1
                          ? (e) =>
                              beginDrag(
                                e,
                                { kind: "hop", index: stage.index, pos: p },
                                hopOrigin.x,
                                hopOrigin.y,
                              )
                          : undefined
                      }
                    >
                      <div className="flex items-center gap-1">
                        {isHop && hopCount > 1 && (
                          <span
                            data-grip
                            aria-hidden="true"
                            className={`flex h-6 w-5 shrink-0 touch-none items-center justify-center text-slate-500 ${disabled ? "" : "cursor-grab hover:text-slate-300"}`}
                            title="拖动调整中转顺序"
                          >
                            <GripVertical size={14} />
                          </span>
                        )}
                        <span className="shrink-0 rounded-md bg-cyan-400/10 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-cyan-300">
                          {p + 1}
                        </span>
                        <h4 className="min-w-0 flex-1 truncate text-[13px] font-semibold text-slate-100">
                          {stage.label}
                          <span className="ml-1 font-normal text-slate-500">
                            · {real.length} 台
                          </span>
                        </h4>
                        {isHop && (
                          <span
                            data-nodrag
                            className="flex shrink-0 items-center"
                          >
                            {hopCount > 1 && (
                              <>
                                <button
                                  aria-label={`前移${stage.label}`}
                                  className={iconBtn}
                                  disabled={disabled || stage.index === 0}
                                  title="前移此中转"
                                  type="button"
                                  onClick={() =>
                                    move({
                                      kind: "hop",
                                      from: stage.index,
                                      to: stage.index - 1,
                                    })
                                  }
                                >
                                  <ArrowLeft size={13} />
                                </button>
                                <button
                                  aria-label={`后移${stage.label}`}
                                  className={iconBtn}
                                  disabled={
                                    disabled || stage.index === hopCount - 1
                                  }
                                  title="后移此中转"
                                  type="button"
                                  onClick={() =>
                                    move({
                                      kind: "hop",
                                      from: stage.index,
                                      to: stage.index + 1,
                                    })
                                  }
                                >
                                  <ArrowRight size={13} />
                                </button>
                              </>
                            )}
                            <button
                              aria-label={`删除${stage.label}`}
                              className={`${iconBtn} hover:text-rose-300`}
                              disabled={disabled || real.length > 0}
                              title={
                                real.length
                                  ? "仅可删除空的中转（先移走或删除其中节点）"
                                  : "删除此中转"
                              }
                              type="button"
                              onClick={() =>
                                move({ kind: "removeHop", index: stage.index })
                              }
                            >
                              <X size={13} />
                            </button>
                          </span>
                        )}
                      </div>
                      <p className="truncate pl-0.5 text-[11px] text-slate-500">
                        {sub}
                      </p>
                    </div>

                    {/* members */}
                    {real.map((member, j) => {
                      const node = byId.get(member.nodeId);
                      const isSel = selected === member.nodeId;
                      const dragged =
                        dragPayload?.kind === "member" &&
                        dragPayload.nodeId === member.nodeId;
                      const prev = stages[p - 1],
                        next = stages[p + 1];
                      const transfer = (
                        to?: TopologyStage<TopologyMember>,
                      ): TopologyMove | null =>
                        to
                          ? {
                              kind: "transfer",
                              from: ref,
                              to: refOf(to),
                              nodeId: member.nodeId,
                            }
                          : null;
                      const left = transfer(prev),
                        right = transfer(next);
                      const canMoveOut = online(member.nodeId);
                      const outTitle = (to?: TopologyStage<TopologyMember>) =>
                        !to
                          ? ""
                          : canMoveOut
                            ? `移到${to.label}`
                            : "离线节点不能移到其他阶段";
                      const slotLine =
                        isOver &&
                        drag?.slot === j &&
                        dragPayload?.kind === "member" &&
                        dragPayload.pos === p;
                      const actions = (
                        <div
                          data-nodrag
                          className="absolute bottom-1.5 left-2.5 right-1.5 flex items-center gap-0.5"
                        >
                          {stages.length > 1 && (
                            <button
                              aria-label={`将节点 ${member.nodeId} ${outTitle(prev) || "左移"}`}
                              className={iconBtn}
                              disabled={
                                disabled || !left || !canMoveOut || !valid(left)
                              }
                              title={outTitle(prev) || undefined}
                              type="button"
                              onClick={() => left && move(left)}
                            >
                              <ArrowLeft size={13} />
                            </button>
                          )}
                          {orderable && stage.role !== "entry" && (
                            <>
                              <button
                                aria-label={`前移${stage.label}节点 ${member.nodeId}`}
                                className={iconBtn}
                                disabled={disabled || j === 0}
                                title="组内前移（提高优先级）"
                                type="button"
                                onClick={() =>
                                  move({
                                    kind: "member",
                                    role: stage.role as "chain" | "exit",
                                    index: stage.index,
                                    from: j,
                                    to: j - 1,
                                  })
                                }
                              >
                                <ArrowUp size={13} />
                              </button>
                              <button
                                aria-label={`后移${stage.label}节点 ${member.nodeId}`}
                                className={iconBtn}
                                disabled={disabled || j === real.length - 1}
                                title="组内后移"
                                type="button"
                                onClick={() =>
                                  move({
                                    kind: "member",
                                    role: stage.role as "chain" | "exit",
                                    index: stage.index,
                                    from: j,
                                    to: j + 1,
                                  })
                                }
                              >
                                <ArrowDown size={13} />
                              </button>
                            </>
                          )}
                          {stages.length > 1 && (
                            <button
                              aria-label={`将节点 ${member.nodeId} ${outTitle(next) || "右移"}`}
                              className={iconBtn}
                              disabled={
                                disabled ||
                                !right ||
                                !canMoveOut ||
                                !valid(right)
                              }
                              title={outTitle(next) || undefined}
                              type="button"
                              onClick={() => right && move(right)}
                            >
                              <ArrowRight size={13} />
                            </button>
                          )}
                          <span className="flex-1" />
                          <button
                            aria-label={`从${stage.label}移除节点 ${member.nodeId}`}
                            className={`${iconBtn} hover:bg-rose-500/15 hover:text-rose-300`}
                            disabled={disabled}
                            title="移除节点"
                            type="button"
                            onClick={() => {
                              if (selected === member.nodeId) setSelected(null);
                              move({
                                kind: "remove",
                                stage: ref,
                                nodeId: member.nodeId,
                              });
                            }}
                          >
                            <X size={13} />
                          </button>
                        </div>
                      );

                      return (
                        <article
                          key={`${member.nodeId}-${j}`}
                          aria-label={`${node?.name ?? `节点 #${member.nodeId}`}，${stage.label}`}
                          className={`absolute overflow-hidden rounded-[13px] border bg-[#111c2c] shadow-[0_10px_30px_rgba(0,0,0,0.4)] transition-[opacity,border-color] ${
                            isSel
                              ? "border-cyan-300/80 ring-2 ring-cyan-400/30"
                              : "border-[#24384f] hover:border-cyan-400/50"
                          } ${dragged ? "opacity-35" : ""} ${disabled ? "" : "md:cursor-grab"}`}
                          style={{
                            left: INSET,
                            top: rowY(j),
                            width: CARD_W,
                            height: CARD_H,
                          }}
                          onPointerDown={(e) =>
                            beginDrag(
                              e,
                              {
                                kind: "member",
                                nodeId: member.nodeId,
                                stage: ref,
                                pos: p,
                                index: j,
                              },
                              colX(p) + INSET,
                              PAD + rowY(j),
                            )
                          }
                        >
                          {slotLine && (
                            <span
                              aria-hidden="true"
                              className="pointer-events-none absolute inset-0 rounded-[13px] ring-2 ring-inset ring-cyan-400/70"
                            />
                          )}
                          <button
                            aria-expanded={isSel}
                            aria-label={`查看节点 ${member.nodeId} 详情`}
                            className="absolute inset-0 rounded-[13px] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-cyan-400"
                            type="button"
                            onClick={() => select(member.nodeId)}
                          />
                          <div className="pointer-events-none relative">
                            {cardFace(member, stage, false)}
                          </div>
                          <span
                            data-grip
                            aria-hidden="true"
                            className={`absolute right-1 top-2 flex h-7 w-6 items-center justify-center rounded-md text-slate-500 ${disabled ? "" : "touch-none cursor-grab hover:bg-white/5 hover:text-slate-300"}`}
                            title="拖动到其他列"
                          >
                            <GripVertical size={14} />
                          </span>
                          {actions}
                        </article>
                      );
                    })}

                    {/* add node / empty slot */}
                    <button
                      aria-label={`添加节点到${stage.label}`}
                      className={`absolute flex items-center justify-center gap-1.5 rounded-[11px] border border-dashed text-[12px] transition-colors focus-visible:outline-2 focus-visible:outline-cyan-400 disabled:opacity-40 ${
                        picker && sameStage(picker, ref)
                          ? "border-cyan-400/70 bg-cyan-400/10 text-cyan-200"
                          : real.length
                            ? "border-[#2a3b52] text-slate-500 hover:border-cyan-400/50 hover:text-cyan-300"
                            : "border-amber-400/40 bg-amber-400/[0.03] text-amber-200/80 hover:border-cyan-400/50 hover:text-cyan-300"
                      }`}
                      disabled={disabled}
                      style={{
                        left: INSET,
                        top: real.length ? rowY(real.length) : HEAD_H,
                        width: CARD_W,
                        height: real.length ? ADD_H : CARD_H,
                      }}
                      type="button"
                      onClick={() => openPicker(ref)}
                    >
                      <Plus size={13} />
                      {real.length ? "添加节点" : "尚无节点 · 点击添加或拖入"}
                    </button>
                  </section>
                );
              })}

              {/* final target */}
              <div
                className="absolute"
                style={{ left: targetBox.x, top: PAD, width: TARGET_W }}
              >
                <div className="flex h-[70px] items-center px-1 text-[12px] font-semibold text-slate-400">
                  目标
                </div>
              </div>
              <div
                className="absolute flex items-center gap-2 rounded-[11px] border border-dashed border-[#2a3b52] bg-[#0f1a29]/90 px-3"
                style={{
                  left: targetBox.x,
                  top: targetBox.y,
                  width: TARGET_W,
                  height: TARGET_H,
                }}
              >
                <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-sky-400/10 text-sky-300">
                  <Globe size={14} />
                </span>
                <span className="min-w-0 text-[11px] leading-4">
                  <span className="block text-slate-300">最终目标</span>
                  <span className="block text-slate-500">在转发管理配置</span>
                </span>
              </div>

              {/* drag ghost */}
              {drag &&
                dragPayload?.kind === "member" &&
                (() => {
                  const stage = stages[dragPayload.pos];
                  const member = stage?.members.find(
                    (m) => m.nodeId === dragPayload.nodeId,
                  );

                  return member ? (
                    <div
                      className="pointer-events-none absolute z-30"
                      style={{ left: drag.x, top: drag.y, width: CARD_W }}
                    >
                      <div
                        className={`relative overflow-hidden rounded-[13px] border bg-[#111c2c]/95 shadow-[0_18px_40px_rgba(0,0,0,0.55)] ${
                          drag.action
                            ? "border-cyan-300/80"
                            : "border-[#24384f]"
                        }`}
                        style={{ height: CARD_H - 30 }}
                      >
                        {cardFace(member, stage, true)}
                      </div>
                      {drag.reason && (
                        <div className="mt-1.5 inline-block rounded-full border border-rose-400/40 bg-[#0b1422] px-2 py-0.5 text-[10.5px] text-rose-200">
                          {drag.reason}
                        </div>
                      )}
                    </div>
                  ) : null;
                })()}
              {drag && dragPayload?.kind === "hop" && (
                <div
                  className={`pointer-events-none absolute z-30 rounded-full border bg-[#0f1a29] px-3 py-1 text-[12px] text-cyan-200 shadow-lg ${
                    drag.action ? "border-cyan-300/80" : "border-[#2a3b52]"
                  }`}
                  style={{ left: drag.x + 8, top: drag.y + 20 }}
                >
                  {stages[dragPayload.pos]?.label}
                </div>
              )}
            </div>
          </div>
        </div>

        {pickerStage && picker ? (
          <NodePicker
            key={`${picker.role}-${picker.index}`}
            disabled={disabled}
            nodes={nodes}
            stageLabel={pickerStage.label}
            usage={usage}
            onClose={() => setPicker(null)}
            onPick={(nodeId) => move({ kind: "add", stage: picker, nodeId })}
          />
        ) : selectedInfo ? (
          <MemberInspector
            member={selectedInfo.member}
            node={byId.get(selectedInfo.member.nodeId)}
            order={{ index: selectedInfo.index, total: selectedInfo.total }}
            stage={selectedInfo.stage}
            onClose={() => setSelected(null)}
          />
        ) : (
          <p className="text-[11px] text-default-500">
            点击节点卡片查看协议、策略、权重与 NAT 映射详情。
          </p>
        )}

        {warnings.length > 0 && (
          <div
            className="rounded-lg border border-warning/30 bg-warning/5 p-3 text-xs text-warning"
            role="status"
          >
            <p className="font-medium">草稿提醒（不代替后端校验）</p>
            {warnings.map((w) => (
              <p key={w} className="mt-1">
                {w}
              </p>
            ))}
          </div>
        )}
      </div>
    </details>
  );
}
