import { useCallback, useEffect, useState } from "react";
import { Wallet } from "lucide-react";

import { blankCost, costEstimate, type CostInput } from "./cost-plan";

import { Card, CardBody } from "@/shadcn-bridge/heroui/card";
import Network from "@/api/network";
interface AssetNode {
  id: number;
  name: string;
  expiryTime?: number;
  connectionStatus?: string;
}
type SavedPlan = { plan: CostInput & { cycleDays: number }; savedAt: number };
const fields: Array<[keyof CostInput, string]> = [
  ["monthly", "月基础成本（元）"],
  ["quotaGB", "周期流量配额（GB）"],
  ["usedGB", "本周期已用（GB）"],
  ["daysLeft", "距重置剩余天数"],
  ["extraGB", "每个额外流量包（GB）"],
  ["extraCost", "每个流量包价格（元）"],
];
const fmt = (n: number | null) =>
  n === null || !Number.isFinite(n)
    ? "待填写"
    : n.toLocaleString("zh-CN", { maximumFractionDigits: 2 });

// The keyed editor deliberately isolates state and pending requests per node.
// A failed load cannot overwrite existing data with a blank form.
function NodeCostEditor({
  node,
  onSnapshot,
}: {
  node: AssetNode;
  onSnapshot: (id: number, plan: SavedPlan) => void;
}) {
  const [current, setCurrent] = useState<CostInput>(blankCost);
  const [cycle, setCycle] = useState("30");
  const [savedAt, setSavedAt] = useState(0);
  const [busy, setBusy] = useState(true);
  const [loaded, setLoaded] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [message, setMessage] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    let active = true;

    setBusy(true);
    setLoaded(false);
    setMessage("");
    void Network.post<SavedPlan>("/node/asset-plan/get", { nodeId: node.id })
      .then((res) => {
        if (!active) return;
        if (res.code !== 0 || !res.data?.plan) {
          setMessage(res.msg || "读取失败，请重试");
          setBusy(false);

          return;
        }
        const { cycleDays, ...values } = res.data.plan;

        onSnapshot(node.id, res.data);
        setCurrent(values);
        setCycle(String(cycleDays));
        setSavedAt(res.data.savedAt);
        setLoaded(true);
        setDirty(false);
        setBusy(false);
      })
      .catch(() => {
        if (active) {
          setMessage("读取失败，请重试");
          setBusy(false);
        }
      });

    return () => {
      active = false;
    };
  }, [node.id, reload, onSnapshot]);
  const result = costEstimate(current, Number(cycle));
  const save = async () => {
    if (busy || !loaded || !dirty) return;
    const cycleDays = Number(cycle);

    if (!Number.isInteger(cycleDays) || cycleDays < 1 || cycleDays > 366) {
      setMessage("请输入 1–366 天的整数周期");

      return;
    }
    setBusy(true);
    setMessage("");
    try {
      const res = await Network.post<SavedPlan>("/node/asset-plan/save", {
        nodeId: node.id,
        plan: { ...current, cycleDays },
      });

      if (res.code !== 0 || !res.data?.plan) {
        setMessage(res.msg || "保存失败，请重试");

        return;
      }
      const { cycleDays: days, ...values } = res.data.plan;

      onSnapshot(node.id, res.data);
      setCurrent(values);
      setCycle(String(days));
      setSavedAt(res.data.savedAt);
      setDirty(false);
      setMessage("已保存至主控数据库");
    } catch {
      setMessage("保存失败，请重试");
    } finally {
      setBusy(false);
    }
  };
  const disabled = busy || !loaded;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 text-xs text-default-500">
        <span>
          {node.name} ·{" "}
          {savedAt
            ? `上次保存：${new Date(savedAt).toLocaleString()}`
            : "尚无保存记录"}
        </span>
        {dirty && (
          <span className="text-warning">有未保存修改，切换节点将丢弃</span>
        )}
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="text-sm">
            完整计费周期（天）
            <input
              className="mt-1 w-full rounded-lg border border-divider bg-background p-2"
              disabled={disabled}
              max="366"
              min="1"
              type="number"
              value={cycle}
              onChange={(e) => {
                setCycle(e.target.value);
                setDirty(true);
              }}
            />
          </label>
          {fields.map(([key, label]) => (
            <label key={key} className="text-sm">
              {label}
              <input
                className="mt-1 w-full rounded-lg border border-divider bg-background p-2"
                disabled={disabled}
                min="0"
                step="any"
                type="number"
                value={current[key]}
                onChange={(e) => {
                  setCurrent((p) => ({ ...p, [key]: e.target.value }));
                  setDirty(true);
                }}
              />
            </label>
          ))}
        </div>
        <div className="rounded-xl border border-divider bg-content2/40 p-4 space-y-3">
          <div className="text-xs text-default-500">预计周期总成本（元）</div>
          <div className="text-3xl font-bold text-primary">
            {fmt(result.total)}
          </div>
          {[
            ["剩余流量 (GB)", result.remaining],
            ["预计周期流量 (GB)", result.forecast],
            ["预计缺口 (GB)", result.shortage],
            ["需额外购买包数", result.packs],
            ["预计额外成本 (元)", result.extra],
          ].map(([label, value]) => (
            <div
              key={String(label)}
              className="flex justify-between gap-2 text-sm"
            >
              <span>{label}</span>
              <b>{fmt(value as number | null)}</b>
            </div>
          ))}
          <p className="text-xs text-default-600">
            按录入时点的已用流量与剩余天数进行线性预测，不会自动随日期更新。假设流量包可累加；重置型套餐需人工核算。
          </p>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <button
          className="rounded-lg bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-50"
          disabled={disabled || !dirty}
          type="button"
          onClick={() => void save()}
        >
          保存节点规划
        </button>
        <button
          className="rounded-lg border border-divider px-4 py-2 text-sm disabled:opacity-50"
          disabled={busy}
          type="button"
          onClick={() => {
            if (!dirty || window.confirm("放弃未保存的修改？"))
              setReload((n) => n + 1);
          }}
        >
          重新读取
        </button>
        {busy && <span className="text-sm text-default-500">处理中…</span>}
        {message && (
          <span className="text-sm text-default-600" role="status">
            {message}
          </span>
        )}
      </div>
    </div>
  );
}
export function CostPlanner({ nodes }: { nodes: AssetNode[] }) {
  const [selected, setSelected] = useState("");
  const node = nodes.find((n) => String(n.id) === selected);
  const [snapshots, setSnapshots] = useState<Record<number, SavedPlan>>({});
  const onSnapshot = useCallback(
    (id: number, plan: SavedPlan) =>
      setSnapshots((prev) => ({ ...prev, [id]: plan })),
    [],
  );
  const estimates = nodes
    .filter((n) => snapshots[n.id]?.savedAt > 0)
    .map((n) =>
      costEstimate(snapshots[n.id].plan, snapshots[n.id].plan.cycleDays),
    );
  const complete = estimates.filter((e) => e.total !== null);

  return (
    <Card className="mb-6">
      <CardBody>
        <details>
          <summary className="flex cursor-pointer items-center gap-3 font-semibold">
            <Wallet className="w-5 h-5 text-primary" />
            节点成本与流量预测{" "}
            <span className="text-xs font-normal text-default-500">
              服务端保存 · 不改变转发
            </span>
          </summary>
          <div className="mt-4 space-y-4">
            <p className="text-sm text-default-600">
              选择本地节点，按供应商计量口径填写并保存。管理员可跨浏览器读取同一节点的规划；不会自动购买流量或调度连接。切换节点前请保存。
            </p>
            <label className="block text-sm font-medium">
              选择节点
              <select
                className="mt-1 block w-full rounded-lg border border-divider bg-content1 p-2 text-foreground"
                value={selected}
                onChange={(e) => setSelected(e.target.value)}
              >
                <option value="">请选择</option>
                {nodes.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.name} #{n.id}
                  </option>
                ))}
              </select>
            </label>
            {node && (
              <NodeCostEditor
                key={node.id}
                node={node}
                onSnapshot={onSnapshot}
              />
            )}
            {estimates.length > 0 && (
              <div className="rounded-lg bg-content2 p-3 text-sm">
                本次已读取的已保存节点：完整估算 {complete.length}/
                {estimates.length} 台；合计{" "}
                <strong>
                  {fmt(complete.reduce((sum, e) => sum + (e.total ?? 0), 0))} 元
                </strong>
                （未访问或未完整填写的节点未计入）
              </div>
            )}
          </div>
        </details>
      </CardBody>
    </Card>
  );
}
