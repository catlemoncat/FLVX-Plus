import { useEffect, useRef, useState } from "react";
import { SlidersHorizontal } from "lucide-react";

import Network from "@/api/network";

type Thresholds = {
  cpu: number;
  memory: number;
  disk: number;
  critical: number;
};
const defaults: Thresholds = { cpu: 85, memory: 85, disk: 90, critical: 95 };
const fields = [
  { key: "cpu", label: "CPU 警告" },
  { key: "memory", label: "内存警告" },
  { key: "disk", label: "磁盘警告" },
  { key: "critical", label: "严重告警" },
] as const;
const valid = (v: Thresholds) =>
  Object.values(v).every((n) => Number.isInteger(n) && n >= 1 && n <= 100) &&
  v.critical >= Math.max(v.cpu, v.memory, v.disk);

export function PlusAlertThresholds() {
  const [draft, setDraft] = useState<Thresholds>(defaults);
  const [ready, setReady] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const mounted = useRef(false),
    flight = useRef(false);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    mounted.current = true;
    setLoading(true);
    setError("");
    Network.get<Thresholds>("/monitor/alerts/thresholds")
      .then((r) => {
        if (!mounted.current) return;
        if (r.code === 0 && r.data && valid(r.data)) {
          setDraft(r.data);
          setReady(true);
        } else setError(r.msg || "读取配置失败");
      })
      .catch(() => {
        if (mounted.current) setError("读取配置失败，请检查网络");
      })
      .finally(() => {
        if (mounted.current) setLoading(false);
      });

    return () => {
      mounted.current = false;
    };
  }, [loadAttempt]);
  async function save() {
    if (!ready || !valid(draft) || flight.current) return;
    flight.current = true;
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const r = await Network.post<Thresholds>(
        "/monitor/alerts/thresholds",
        draft,
      );

      if (!mounted.current) return;
      if (r.code === 0 && r.data && valid(r.data)) {
        setDraft(r.data);
        setMessage(
          "已保存。下一轮后台检测采用新阈值，已有告警仍需连续确认后才能恢复。",
        );
      } else setError(r.msg || "保存失败");
    } catch {
      if (mounted.current) setError("保存失败，请检查网络");
    } finally {
      flight.current = false;
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <details className="mb-6 rounded-2xl border border-default-200 bg-content1 p-4 sm:p-5">
      <summary className="flex cursor-pointer items-center gap-3 font-semibold">
        <span className="rounded-xl bg-primary/10 p-2 text-primary">
          <SlidersHorizontal className="h-5 w-5" />
        </span>
        自定义资源告警阈值
      </summary>
      <p className="mt-3 text-sm text-default-500">
        全局配置，同时用于实时快照和持续告警。三轮确认与故障保护保持不变。
      </p>
      {!ready ? (
        loading ? (
          <p className="mt-3 text-sm text-default-500">正在读取配置…</p>
        ) : (
          <button
            className="mt-3 rounded-lg border border-default-200 px-4 py-2 text-sm"
            type="button"
            onClick={() => setLoadAttempt((n) => n + 1)}
          >
            重新读取配置
          </button>
        )
      ) : (
        <form
          className="mt-4"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {fields.map((f) => (
              <label key={f.key} className="rounded-xl bg-content2 p-3 text-sm">
                <span className="text-default-600">{f.label}（%）</span>
                <input
                  required
                  className="mt-2 w-full rounded-lg border border-default-200 bg-content1 p-2 text-lg font-semibold tabular-nums"
                  disabled={busy}
                  max={100}
                  min={1}
                  step={1}
                  type="number"
                  value={Number.isNaN(draft[f.key]) ? "" : draft[f.key]}
                  onChange={(e) =>
                    setDraft((v) => ({
                      ...v,
                      [f.key]:
                        e.target.value === "" ? NaN : Number(e.target.value),
                    }))
                  }
                />
              </label>
            ))}
          </div>
          {!valid(draft) && (
            <p className="mt-2 text-sm text-danger">
              请输入 1–100 的整数，严重阈值不能低于任何警告阈值。
            </p>
          )}
          <div className="mt-3 flex flex-wrap gap-2">
            <button
              className="rounded-lg bg-primary px-4 py-2 text-sm text-white disabled:opacity-50"
              disabled={busy || !valid(draft)}
              type="submit"
            >
              {busy ? "保存中…" : "保存阈值"}
            </button>
            <button
              className="rounded-lg border border-default-200 px-4 py-2 text-sm"
              disabled={busy}
              type="button"
              onClick={() => {
                setDraft(defaults);
                setMessage("");
              }}
            >
              恢复默认草稿
            </button>
          </div>
        </form>
      )}
      {error && (
        <p className="mt-3 text-sm text-danger" role="alert">
          {error}
        </p>
      )}
      {message && (
        <p className="mt-3 text-sm text-success" role="status">
          {message}
        </p>
      )}
    </details>
  );
}
