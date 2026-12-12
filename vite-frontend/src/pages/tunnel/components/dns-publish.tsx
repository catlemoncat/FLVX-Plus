import type { CapacityTunnel } from "../capacity";

import { useState, useRef } from "react";
import { Globe } from "lucide-react";

import { Card, CardBody } from "@/shadcn-bridge/heroui/card";
import Network from "@/api/network";
type Node = {
  id: number;
  name: string;
  status: number;
  serverIp?: string;
  serverIpV4?: string;
  serverIpV6?: string;
};
type DNSRecord = {
  id?: string;
  name: string;
  type: string;
  content: string;
  ttl: number;
  proxied: boolean;
};
type Plan = {
  name: string;
  existing: DNSRecord[];
  missing: DNSRecord[];
  blockers: string[];
  fingerprint: string;
  created: DNSRecord[];
};
const field =
  "mt-1 block w-full rounded-lg border border-divider bg-content1 px-3 py-2 text-sm text-foreground disabled:opacity-50";
const button =
  "rounded-lg border border-divider px-3 py-2 text-sm disabled:opacity-50";

export function DNSPublish({
  tunnels,
  nodes,
}: {
  tunnels: CapacityTunnel[];
  nodes: Node[];
}) {
  const [provider, setProvider] = useState("dns-publish");
  const [selected, setSelected] = useState("");
  const [name, setName] = useState("");
  const [addresses, setAddresses] = useState("");
  const [ttl, setTTL] = useState("300");
  const [confirm, setConfirm] = useState("");
  const [plan, setPlan] = useState<Plan | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const busyRef = useRef(false);
  const [created, setCreated] = useState<DNSRecord[]>([]);
  const tunnel = tunnels.find((t) => String(t.id) === selected);
  const entries = (tunnel?.inNodeId ?? [])
    .map((n) => nodes.find((v) => v.id === n.nodeId))
    .filter((n): n is Node => !!n);
  const invalidate = () => {
    setPlan(null);
    setConfirm("");
    setCreated([]);
    setMessage("");
  };
  const add = (ip: string) => {
    if (busyRef.current) return;
    const list = addresses.split(/[\s,;]+/).filter(Boolean);

    if (!list.includes(ip)) setAddresses([...list, ip].join("\n"));
    invalidate();
  };
  const run = async (apply: boolean) => {
    if (busyRef.current) return;
    if (
      apply &&
      (!plan ||
        confirm !== plan.name ||
        plan.blockers.length ||
        !plan.missing.length)
    )
      return;
    busyRef.current = true;
    setBusy(true);
    setMessage("");
    setCreated([]);
    const body = {
      name,
      addresses: addresses.split(/[\s,;]+/).filter(Boolean),
      ttl: Number(ttl),
      ...(apply ? { fingerprint: plan!.fingerprint, confirm } : {}),
    };

    try {
      const r = await Network.post<Plan>(
        `/tunnel/${provider}/${apply ? "apply" : "preview"}`,
        body,
        { timeout: 30000 },
      );

      if (apply) {
        setPlan(null);
        setConfirm("");
        setCreated(Array.isArray(r.data?.created) ? r.data.created : []);
        setMessage(
          r.code === 0
            ? "发布请求完成，请重新预览核对解析。"
            : "发布未全部确认，请重新预览核对。" +
                (!r.transportError ? r.msg || "" : ""),
        );
      } else if (r.code === 0 && r.data?.fingerprint) {
        setPlan(r.data);
        setConfirm("");
        setMessage("预览完成，尚未变更 DNS。");
      } else {
        setPlan(null);
        setMessage(r.transportError ? "连接主控失败" : r.msg || "预览失败");
      }
    } catch {
      setPlan(null);
      setConfirm("");
      setMessage("请求失败，请重新预览核对，不要直接重复发布。");
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  return (
    <Card className="mb-6">
      <CardBody>
        <details>
          <summary className="flex cursor-pointer items-center gap-3 font-semibold">
            <Globe className="h-5 w-5 shrink-0 text-primary" />
            多入口 DNS 发布{" "}
            <span className="text-xs font-normal text-default-500">
              Cloudflare / DNSPod · 手动确认
            </span>
          </summary>
          <div className="mt-4 space-y-4">
            <p className="text-sm text-default-600">
              将同一子域名解析到多台独立入口。主控须配置对应 DNS
              服务商的凭证和区域；本工具只新增缺失的 DNS-only A / AAAA
              记录，不删除或修改旧记录，不自动检测连通性。使用域名须符合云服务商及业务接入要求。
            </p>
            <label className="text-sm">
              DNS 服务商
              <select
                className={field}
                disabled={busy}
                value={provider}
                onChange={(e) => {
                  setProvider(e.target.value);
                  invalidate();
                }}
              >
                <option value="dns-publish">Cloudflare</option>
                <option value="dnspod-publish">DNSPod（默认线路）</option>
              </select>
            </label>
            {provider === "dnspod-publish" && (
              <p className="text-xs text-default-500">
                DNSPod 仅支持默认线路、普通启用记录。新增后至少等待 40
                秒再预览；暂不支持自动摘除、运营商分线路和权重 DNS。
              </p>
            )}
            <div className="grid gap-3 md:grid-cols-2">
              <label className="text-sm">
                参考隧道（可选）
                <select
                  className={field}
                  disabled={busy}
                  value={selected}
                  onChange={(e) => {
                    setSelected(e.target.value);
                    setAddresses("");
                    invalidate();
                  }}
                >
                  <option value="">手动输入地址</option>
                  {tunnels.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} #{t.id}
                    </option>
                  ))}
                </select>
              </label>
              <label className="text-sm">
                完整子域名
                <input
                  className={field}
                  disabled={busy}
                  maxLength={253}
                  placeholder="entry.example.com"
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value);
                    invalidate();
                  }}
                />
              </label>
            </div>
            {entries.length > 0 && (
              <div className="rounded-xl border border-divider bg-content2/30 p-3 space-y-2">
                <p className="text-xs text-default-600">
                  点击地址加入候选列表；请核实公网地址、共同监听端口和实际连通性。面板状态不等于
                  DNS 健康检测。
                </p>
                {entries.map((n) => (
                  <div
                    key={n.id}
                    className="flex flex-wrap gap-2 items-center text-sm"
                  >
                    <span className="font-medium">{n.name}</span>
                    <span className="text-xs text-default-500">
                      {n.status === 1 ? "面板在线" : "面板非在线"}
                    </span>
                    {[
                      ...new Set(
                        [n.serverIpV4, n.serverIpV6, n.serverIp].filter(
                          (s): s is string => !!s,
                        ),
                      ),
                    ].map((ip) => (
                      <button
                        key={ip}
                        className={button + " break-all"}
                        disabled={busy}
                        type="button"
                        onClick={() => add(ip)}
                      >
                        {ip}
                      </button>
                    ))}
                  </div>
                ))}
              </div>
            )}
            <div className="grid gap-3 md:grid-cols-[2fr_1fr]">
              <label className="text-sm">
                待发布公网 IP（每行一个，最多 16 个）
                <textarea
                  className={field}
                  disabled={busy}
                  maxLength={1500}
                  rows={4}
                  value={addresses}
                  onChange={(e) => {
                    setAddresses(e.target.value);
                    invalidate();
                  }}
                />
              </label>
              <label className="text-sm">
                TTL（秒）
                <input
                  className={field}
                  disabled={busy}
                  max={86400}
                  min={60}
                  type="number"
                  value={ttl}
                  onChange={(e) => {
                    setTTL(e.target.value);
                    invalidate();
                  }}
                />
              </label>
            </div>
            <button
              className="rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
              disabled={busy || !name.trim() || !addresses.trim()}
              type="button"
              onClick={() => void run(false)}
            >
              读取并预览
            </button>
            {plan && (
              <section className="rounded-xl border border-divider p-4 space-y-3">
                <div className="grid grid-cols-3 gap-2">
                  {[
                    ["现有记录", plan.existing.length],
                    ["待新增", plan.missing.length],
                    ["冲突", plan.blockers.length],
                  ].map(([label, count]) => (
                    <div key={label} className="rounded-lg bg-content2 p-3">
                      <div className="text-xs text-default-500">{label}</div>
                      <div className="text-xl font-semibold">{count}</div>
                    </div>
                  ))}
                </div>
                {plan.existing.map((r, i) => (
                  <div
                    key={`old-${i}`}
                    className="flex flex-wrap justify-between gap-2 text-sm"
                  >
                    <span className="break-all">
                      {r.type} · {r.content}
                    </span>
                    <span className="text-default-500">
                      现有 · {r.proxied ? "代理" : "仅 DNS"} · TTL {r.ttl}
                    </span>
                  </div>
                ))}
                {plan.missing.map((r) => (
                  <div
                    key={r.content}
                    className="flex flex-wrap justify-between gap-2 text-sm"
                  >
                    <span className="break-all">
                      {r.type} · {r.content}
                    </span>
                    <span className="text-success">待新增 · 仅 DNS</span>
                  </div>
                ))}
                {plan.blockers.map((b, i) => (
                  <p key={i} className="text-sm text-warning break-all">
                    {b}
                  </p>
                ))}
                {!plan.blockers.length && !!plan.missing.length && (
                  <>
                    <p className="text-xs text-default-600">
                      发布会立即请求修改权威
                      DNS，缓存可能延迟生效。请确认入口已经可以正常接收业务。
                    </p>
                    <label className="text-sm">
                      输入 {plan.name} 确认
                      <input
                        autoComplete="off"
                        className={field}
                        disabled={busy}
                        value={confirm}
                        onChange={(e) => setConfirm(e.target.value)}
                      />
                    </label>
                    <button
                      className="rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
                      disabled={busy || confirm !== plan.name}
                      type="button"
                      onClick={() => void run(true)}
                    >
                      确认新增解析
                    </button>
                  </>
                )}
              </section>
            )}
            {created.length > 0 && (
              <div className="rounded-lg border border-divider p-3 text-sm">
                本次已确认新增：{created.map((r) => r.content).join("、")}
              </div>
            )}
            {(message || busy) && (
              <p className="text-sm text-default-600" role="status">
                {busy ? "正在请求…" : message}
              </p>
            )}
          </div>
        </details>
      </CardBody>
    </Card>
  );
}
