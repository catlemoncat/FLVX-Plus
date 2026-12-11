import { useEffect, useState } from "react";

import Network from "@/api/network";
type View = {
  mode: string;
  at: number;
  groups?: {
    name: string;
    problem?: string;
    result?: {
      ready: boolean;
      expiresAt: number;
      rows: {
        nodeId: number;
        name: string;
        weight: number;
        share: number;
        problem?: string;
      }[];
    };
  }[];
};
export function PlusWeightObserve() {
  const [v, setV] = useState<View | null>(null),
    [msg, setMsg] = useState("");

  useEffect(() => {
    let active = true;
    let busy = false;
    const load = async () => {
      if (busy) return;
      busy = true;
      try {
        const r = await Network.get<View>("/tunnel/weight-plan/observe");

        if (active) {
          if (r.code === 0 && r.data) {
            setV(r.data);
            setMsg("");
          } else {
            setV(null);
            setMsg(r.msg || "读取失败");
          }
        }
      } catch {
        if (active) {
          setV(null);
          setMsg("读取失败");
        }
      } finally {
        busy = false;
      }
    };

    void load();
    const timer = window.setInterval(() => void load(), 60000);

    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, []);

  return (
    <details className="mb-6 rounded-2xl border border-default-200 bg-content1 p-4">
      <summary className="cursor-pointer font-semibold">
        后台智能调度观察
      </summary>
      <p className="mt-3 text-sm text-default-500">
        每60秒重新计算推荐；仅观察，不重载 Agent，不修改在线连接或隧道。
      </p>
      {v && (
        <div className="mt-3 space-y-3">
          <p className="text-sm">
            状态：
            {(
              {
                off: "关闭",
                waiting: "等待首次采样",
                invalid: "配置错误",
                observe: "观察中",
              } as Record<string, string>
            )[v.mode] || v.mode}
          </p>
          {v.groups?.map((g) => (
            <section
              key={g.name}
              className="rounded-lg border border-default-200 p-3 space-y-2"
            >
              <h3 className="font-medium">{g.name}</h3>
              {g.problem && <p className="text-warning text-sm">{g.problem}</p>}
              {g.result && (
                <>
                  <p className="text-xs text-default-500">
                    {Date.now() > g.result.expiresAt
                      ? "推荐已过期"
                      : g.result.ready
                        ? "推荐可供参考"
                        : "存在阻断条件"}
                  </p>
                  {g.result.rows.map((r) => (
                    <div
                      key={r.nodeId}
                      className="flex justify-between gap-2 text-sm"
                    >
                      <span>{r.name || r.nodeId}</span>
                      <span>
                        {r.problem ||
                          `权重 ${r.weight} · ${(r.share * 100).toFixed(1)}%`}
                      </span>
                    </div>
                  ))}
                </>
              )}
            </section>
          ))}
        </div>
      )}
      {msg && <p className="text-sm text-warning">{msg}</p>}
    </details>
  );
}
