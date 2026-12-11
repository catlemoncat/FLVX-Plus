import { useEffect, useRef, useState } from "react";

import Network from "@/api/network";
type Rules = { cpu: number; memory: number; disk: number; critical: number };
type Node = {
  nodeId: number;
  createdAt: number;
  name: string;
  rules: Rules | null;
};
type View = { nodes: Node[]; defaults: Rules };
const fields = [
  ["cpu", "CPU"],
  ["memory", "内存"],
  ["disk", "磁盘"],
  ["critical", "严重"],
] as const;
const valid = (r: Rules) =>
  Object.values(r).every((x) => Number.isInteger(x) && x >= 1 && x <= 100) &&
  r.critical >= Math.max(r.cpu, r.memory, r.disk);

export function PlusNodeThresholds() {
  const [v, setV] = useState<View | null>(null),
    [selected, setSelected] = useState(""),
    [draft, setDraft] = useState<Rules | null>(null),
    [msg, setMsg] = useState(""),
    [busy, setBusy] = useState(false);
  const flight = useRef(false),
    mounted = useRef(false);
  const [loadAttempt, setLoadAttempt] = useState(0),
    [loading, setLoading] = useState(true);
  const key = (n: Node) => `${n.nodeId}:${n.createdAt}`;

  useEffect(() => {
    mounted.current = true;
    setLoading(true);
    setMsg("");
    void Network.get<View>("/monitor/alerts/node-thresholds")
      .then((r) => {
        if (!mounted.current) return;
        if (r.code === 0 && r.data) setV(r.data);
        else setMsg(r.msg || "读取失败");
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
  const n = v?.nodes.find((n) => key(n) === selected);

  async function save(rules: Rules | null) {
    if (!n || flight.current || (rules && !valid(rules))) return;
    flight.current = true;
    setBusy(true);
    try {
      const r = await Network.post<View>("/monitor/alerts/node-thresholds", {
        nodeId: n.nodeId,
        createdAt: n.createdAt,
        rules,
      });

      if (!mounted.current) return;
      if (r.code === 0 && r.data) {
        setV(r.data);
        const next = r.data.nodes.find((x) => key(x) === selected);

        setDraft(next?.rules || r.data.defaults);
        setMsg("已保存，后续采样按新规则确认。");
      } else setMsg(r.msg || "保存失败");
    } catch {
      if (mounted.current) setMsg("保存失败");
    } finally {
      flight.current = false;
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <details className="mb-6 rounded-2xl border border-default-200 bg-content1 p-4">
      <summary className="cursor-pointer font-semibold">
        独立节点告警规则
      </summary>
      <div className="mt-3 space-y-3">
        <p className="text-sm text-default-500">
          未设置独立规则的节点继承全局阈值。
        </p>
        {!v && !loading && (
          <button
            className="rounded-lg border border-default-200 px-4 py-2 text-sm"
            type="button"
            onClick={() => setLoadAttempt((n) => n + 1)}
          >
            重新读取节点列表
          </button>
        )}
        <select
          className="w-full rounded-lg border border-default-200 bg-content1 p-2 text-sm"
          disabled={busy || !v}
          value={selected}
          onChange={(e) => {
            const s = e.target.value;

            setSelected(s);
            setDraft(
              v?.nodes.find((n) => key(n) === s)?.rules || v?.defaults || null,
            );
            setMsg("");
          }}
        >
          <option value="">选择节点</option>
          {v?.nodes.map((n) => (
            <option key={key(n)} value={key(n)}>
              {n.name} · {n.rules ? "独立" : "全局"}
            </option>
          ))}
        </select>
        {n && draft && (
          <>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              {fields.map(([k, label]) => (
                <label key={k} className="text-sm">
                  {label} (%)
                  <input
                    className="mt-1 w-full rounded-lg border border-default-200 bg-content1 p-2"
                    disabled={busy}
                    max={100}
                    min={1}
                    step={1}
                    type="number"
                    value={Number.isNaN(draft[k]) ? "" : draft[k]}
                    onChange={(e) =>
                      setDraft({
                        ...draft,
                        [k]:
                          e.target.value === "" ? NaN : Number(e.target.value),
                      })
                    }
                  />
                </label>
              ))}
            </div>
            <div className="flex flex-wrap gap-2">
              <button
                className="rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
                disabled={busy || !valid(draft)}
                type="button"
                onClick={() => void save(draft)}
              >
                保存独立规则
              </button>
              <button
                className="rounded-lg border border-default-200 px-4 py-2 text-sm disabled:opacity-50"
                disabled={busy || !n.rules}
                type="button"
                onClick={() => void save(null)}
              >
                恢复全局规则
              </button>
            </div>
          </>
        )}
        {msg && (
          <p className="text-sm text-default-600" role="status">
            {msg}
          </p>
        )}
      </div>
    </details>
  );
}
