import { useEffect, useRef, useState } from "react";
import { Cable } from "lucide-react";

import { Card, CardBody } from "@/shadcn-bridge/heroui/card";
import Network from "@/api/network";

export type LineEntry = {
  label: string;
  kind: string;
  mode: "direct" | "nat";
  ip: string;
  port: number;
  listenIp: string;
  listenPort: number;
  note: string;
};
type Pool = { entries: LineEntry[]; revision: number; savedAt: number };
type NodeRef = { id: number; name: string };
const blank = (): LineEntry => ({
  label: "",
  kind: "iepl",
  mode: "direct",
  ip: "",
  port: 0,
  listenIp: "",
  listenPort: 0,
  note: "",
});
const kinds = [
  ["ix", "IX"],
  ["iepl", "IEPL"],
  ["public", "公网"],
  ["private", "内网"],
  ["other", "其他"],
];
const inputClass =
  "mt-1 block w-full rounded-lg border border-divider bg-content1 px-3 py-2 text-sm text-foreground disabled:opacity-50";
const btn =
  "rounded-lg border border-divider px-3 py-2 text-sm disabled:opacity-50";

function usePool(nodeId: number, enabled: boolean) {
  const [pool, setPool] = useState<Pool | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    if (!enabled) return;
    let live = true;

    setBusy(true);
    setPool(null);
    setMessage("");
    void Network.post<Pool>("/node/line-pool/get", { nodeId })
      .then((r) => {
        if (!live) return;
        if (r.code === 0 && Array.isArray(r.data?.entries)) {
          setPool(r.data);
        } else setMessage(r.msg || "读取失败");
      })
      .catch(() => {
        if (live) setMessage("读取失败");
      })
      .finally(() => {
        if (live) setBusy(false);
      });

    return () => {
      live = false;
    };
  }, [nodeId, enabled, reload]);

  return {
    pool,
    setPool,
    busy,
    message,
    setMessage,
    reload: () => setReload((v) => v + 1),
  };
}
function Editor({ node }: { node: NodeRef }) {
  const { pool, setPool, busy, message, setMessage, reload } = usePool(
    node.id,
    true,
  );
  const [entries, setEntries] = useState<LineEntry[]>([]);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);

  useEffect(() => {
    if (pool) {
      setEntries(pool.entries);
      setDirty(false);
    }
  }, [pool]);
  const disabled = busy || saving || !pool;
  const change = (i: number, patch: Partial<LineEntry>) => {
    setEntries((old) => old.map((v, j) => (j === i ? { ...v, ...patch } : v)));
    setDirty(true);
  };
  const save = async () => {
    if (disabled || !dirty || !pool || savingRef.current) return;
    savingRef.current = true;
    setSaving(true);
    setMessage("");
    try {
      const r = await Network.post<Pool>("/node/line-pool/save", {
        nodeId: node.id,
        revision: pool.revision,
        entries,
      });

      if (r.code === 0 && Array.isArray(r.data?.entries)) {
        setPool(r.data);
        setMessage("已保存，现有隧道未修改");
      } else setMessage(r.msg || "保存失败");
    } catch {
      setMessage("保存失败");
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap justify-between gap-2 text-xs text-default-500">
        <span>
          {node.name} ·{" "}
          {pool?.savedAt ? new Date(pool.savedAt).toLocaleString() : "尚无记录"}{" "}
          · {entries.length}/32
        </span>
        {dirty && <span className="text-warning">尚未保存</span>}
      </div>
      {pool && entries.length === 0 && (
        <div className="rounded-xl border border-dashed border-divider p-5 text-center text-sm text-default-500">
          还没有登记专线地址，点击添加。
        </div>
      )}
      {entries.map((e, i) => (
        <div
          key={i}
          className="rounded-xl border border-divider bg-content2/30 p-3 space-y-3"
        >
          <div className="flex items-center justify-between">
            <span className="font-medium text-sm">端点 {i + 1}</span>
            <button
              className="text-danger text-sm disabled:opacity-50"
              disabled={disabled}
              type="button"
              onClick={() => {
                setEntries((old) => old.filter((_, j) => i !== j));
                setDirty(true);
              }}
            >
              移除
            </button>
          </div>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <label className="text-xs">
              名称
              <input
                className={inputClass}
                disabled={disabled}
                maxLength={60}
                placeholder="广港 IEPL"
                value={e.label}
                onChange={(v) => change(i, { label: v.target.value })}
              />
            </label>
            <label className="text-xs">
              线路类型
              <select
                className={inputClass}
                disabled={disabled}
                value={e.kind}
                onChange={(v) => change(i, { kind: v.target.value })}
              >
                {kinds.map(([k, n]) => (
                  <option key={k} value={k}>
                    {n}
                  </option>
                ))}
              </select>
            </label>
            <label className="text-xs">
              连接方式
              <select
                className={inputClass}
                disabled={disabled}
                value={e.mode}
                onChange={(v) =>
                  change(i, {
                    mode: v.target.value as LineEntry["mode"],
                    port: 0,
                    listenIp: "",
                    listenPort: 0,
                  })
                }
              >
                <option value="direct">直连 IP</option>
                <option value="nat">NAT 映射（登记）</option>
              </select>
            </label>
            <label className="text-xs">
              {e.mode === "nat" ? "外部拨号 IP" : "节点直连 IP"}
              <input
                className={inputClass}
                disabled={disabled}
                placeholder="IPv4 或 IPv6"
                value={e.ip}
                onChange={(v) => change(i, { ip: v.target.value })}
              />
            </label>
            {e.mode === "nat" && (
              <>
                <label className="text-xs">
                  外部端口
                  <input
                    className={inputClass}
                    disabled={disabled}
                    max={65535}
                    min={1}
                    type="number"
                    value={e.port || ""}
                    onChange={(v) =>
                      change(i, { port: Number(v.target.value) })
                    }
                  />
                </label>
                <label className="text-xs">
                  内部监听 IP
                  <input
                    className={inputClass}
                    disabled={disabled}
                    value={e.listenIp}
                    onChange={(v) => change(i, { listenIp: v.target.value })}
                  />
                </label>
                <label className="text-xs">
                  内部端口
                  <input
                    className={inputClass}
                    disabled={disabled}
                    max={65535}
                    min={1}
                    type="number"
                    value={e.listenPort || ""}
                    onChange={(v) =>
                      change(i, { listenPort: Number(v.target.value) })
                    }
                  />
                </label>
              </>
            )}
            <label className="text-xs sm:col-span-2">
              备注
              <input
                className={inputClass}
                disabled={disabled}
                maxLength={240}
                placeholder="供应商、允许的来源网段等（勿填密钥）"
                value={e.note}
                onChange={(v) => change(i, { note: v.target.value })}
              />
            </label>
          </div>
        </div>
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <button
          className={btn}
          disabled={disabled || entries.length >= 32}
          type="button"
          onClick={() => {
            setEntries((old) => [...old, blank()]);
            setDirty(true);
          }}
        >
          添加端点
        </button>
        <button
          className="rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
          disabled={disabled || !dirty}
          type="button"
          onClick={() => void save()}
        >
          保存地址池
        </button>
        <button
          className={btn}
          disabled={busy || saving}
          type="button"
          onClick={() => {
            if (!dirty || window.confirm("放弃未保存的修改？")) reload();
          }}
        >
          重新读取
        </button>
        {(busy || saving) && <span className="text-xs">处理中…</span>}
        {message && (
          <span className="text-sm text-default-600" role="status">
            {message}
          </span>
        )}
      </div>
    </div>
  );
}
export function LinePoolManager({ nodes }: { nodes: NodeRef[] }) {
  const [selected, setSelected] = useState("");
  const node = nodes.find((n) => String(n.id) === selected);

  return (
    <Card className="mb-6">
      <CardBody>
        <details>
          <summary className="flex items-center gap-3 cursor-pointer font-semibold">
            <Cable className="h-5 w-5 text-primary" />
            专线与地址池{" "}
            <span className="text-xs font-normal text-default-500">
              IX / IEPL / NAT
            </span>
          </summary>
          <div className="mt-4 space-y-4">
            <p className="text-sm text-default-600">
              登记节点的专线端点；保存不会变更网络或转发。直连 IP
              必须已配置于节点，才能在单节点隧道中选用。NAT
              映射可在隧道表单中显式选用；登记本身不改变任何运行配置。
            </p>
            <label className="text-sm">
              本地节点
              <select
                className={inputClass}
                value={selected}
                onChange={(e) => setSelected(e.target.value)}
              >
                <option value="">请选择节点</option>
                {nodes.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.name} #{n.id}
                  </option>
                ))}
              </select>
            </label>
            <p className="text-xs text-default-500">
              切换节点前请保存；未保存的草稿不会保留。
            </p>
            {node && <Editor key={node.id} node={node} />}
          </div>
        </details>
      </CardBody>
    </Card>
  );
}
// Only an explicit user action fills the existing tunnel form, never a live rule.
export function LinePoolPicker({
  nodeId,
  allowed,
  onApply,
}: {
  nodeId: number;
  allowed: string[];
  onApply: (ip: string) => void;
}) {
  const [enabled, setEnabled] = useState(false);
  const { pool, busy, message, reload } = usePool(nodeId, enabled);

  return (
    <div className="mt-2 rounded-lg border border-divider p-2 text-xs space-y-2">
      <button
        className="text-primary font-medium"
        type="button"
        onClick={() => setEnabled((v) => !v)}
      >
        {enabled ? "收起专线地址池" : "查看已登记专线地址"}
      </button>
      {enabled && (
        <>
          {busy && <p>读取中…</p>}
          {message && (
            <p>
              {message}{" "}
              <button className="text-primary" type="button" onClick={reload}>
                重试
              </button>
            </p>
          )}
          {pool && pool.entries.length === 0 && (
            <p className="text-default-500">暂无登记；可在节点管理中添加。</p>
          )}
          {pool?.entries.map((e, i) => {
            const can = e.mode === "direct" && allowed.includes(e.ip);

            return (
              <div
                key={i}
                className="flex flex-wrap items-center justify-between gap-2"
              >
                <span className="break-all">
                  {e.label} · {e.ip}
                  {e.mode === "nat" ? ` · 外部端口 ${e.port}（仅登记）` : ""}
                </span>
                <button
                  className="rounded border border-divider px-2 py-1 disabled:opacity-40"
                  disabled={!can}
                  type="button"
                  onClick={() => {
                    if (can) onApply(e.ip);
                  }}
                >
                  {can ? "填入连接 IP" : "不可直接应用"}
                </button>
              </div>
            );
          })}
          <p className="text-default-500">
            仅填入当前表单；仍需按原流程保存。未检测连通性。
          </p>
        </>
      )}
    </div>
  );
}

export type NatPatch = {
  dialIp: string;
  dialPort: number;
  listenIp: string;
  port: number;
  connectIp: string;
};
// Copies a provisioned mapping into the draft. Inventory edits never update a live tunnel.
export function NatEndpointPicker({
  nodeId,
  name,
  current,
  onApply,
}: {
  nodeId: number;
  name: string;
  current: Partial<NatPatch>;
  onApply: (patch: NatPatch) => void;
}) {
  const [open, setOpen] = useState(false);
  const { pool, busy, message, reload } = usePool(nodeId, open);
  const active = !!(current.dialIp || current.dialPort || current.listenIp);
  const fmt = (ip: string, port: number) =>
    `${ip.includes(":") ? `[${ip}]` : ip}:${port}`;

  return (
    <div className="mt-2 rounded-xl border border-divider bg-content2/30 p-3 text-xs space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-medium">{name} · NAT 专线</span>
        <button
          className="text-primary"
          type="button"
          onClick={() => setOpen((v) => !v)}
        >
          {open ? "收起" : "选择已登记映射"}
        </button>
      </div>
      {active && (
        <>
          <div className="grid gap-2 sm:grid-cols-2">
            <div className="rounded-lg bg-content1 p-2">
              <p className="text-default-500">外部拨号</p>
              <p className="break-all font-mono">
                {fmt(current.dialIp || "", current.dialPort || 0)}
              </p>
            </div>
            <div className="rounded-lg bg-content1 p-2">
              <p className="text-default-500">内部监听</p>
              <p className="break-all font-mono">
                {fmt(current.listenIp || "", current.port || 0)}
              </p>
            </div>
          </div>
          <button
            className="text-danger"
            type="button"
            onClick={() => {
              if (
                window.confirm(
                  "清除 NAT 配置？保存后节点将使用默认地址和端口。",
                )
              )
                onApply({
                  dialIp: "",
                  dialPort: 0,
                  listenIp: "",
                  port: 0,
                  connectIp: "",
                });
            }}
          >
            清除映射
          </button>
        </>
      )}
      {open && (
        <>
          {busy && <p>读取中…</p>}
          {message && (
            <p>
              {message}{" "}
              <button className="text-primary" type="button" onClick={reload}>
                重试
              </button>
            </p>
          )}
          {pool?.entries
            .filter((e) => e.mode === "nat")
            .map((e) => (
              <div
                key={`${e.ip}:${e.port}`}
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-content1 p-2"
              >
                <span className="break-all">
                  {e.label} · {fmt(e.ip, e.port)} →{" "}
                  {fmt(e.listenIp, e.listenPort)}
                </span>
                <button
                  className="rounded-md border border-divider px-2 py-1 text-primary"
                  type="button"
                  onClick={() =>
                    onApply({
                      dialIp: e.ip,
                      dialPort: e.port,
                      listenIp: e.listenIp,
                      port: e.listenPort,
                      connectIp: "",
                    })
                  }
                >
                  应用到表单
                </button>
              </div>
            ))}
          {pool && !pool.entries.some((e) => e.mode === "nat") && (
            <p>暂无 NAT 映射，请先在节点管理登记。</p>
          )}
          <p className="text-default-500">
            仅适用本地 Agent 隧道。供应商须已配置映射，内部 IP
            须属于目标节点；保存后才下发。不会创建供应商 NAT
            规则，也不会自动切换映射。
          </p>
        </>
      )}
    </div>
  );
}
