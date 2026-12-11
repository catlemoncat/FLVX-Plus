import type { MonitorNodeApiItem } from "@/api/types";
import type { RealtimeNodeMetric } from "@/pages/node/monitor-view";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";
import {
  RefreshCw,
  LayoutGrid,
  List,
  Server,
  ArrowRightLeft,
} from "lucide-react";

import { useVisibleInterval } from "@/hooks/use-visible-interval";
import { AnimatedPage } from "@/components/animated-page";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Card, CardBody, CardHeader } from "@/shadcn-bridge/heroui/card";
import { getMonitorNodes } from "@/api";
import { summarizeNodes } from "@/pages/node/plus-monitor-summary";
import { getAdminFlag } from "@/utils/session";
import { PlusWeightObserve } from "@/pages/node/plus-weight-observe";
import { PlusNodeThresholds } from "@/pages/node/plus-node-thresholds";
import { PlusNotifications } from "@/pages/node/plus-notifications";
import { PlusAlertThresholds } from "@/pages/node/plus-alert-thresholds";
import { PlusAlertCenter } from "@/pages/node/plus-alert-center";
import { PlusIncidentHistory } from "@/pages/node/plus-incident-history";
import { MonitorView } from "@/pages/node/monitor-view";
import { TunnelMonitorView } from "@/pages/node/tunnel-monitor-view";
import { useNodeRealtime } from "@/pages/node/use-node-realtime";

type MonitorNode = {
  id: number;
  name: string;
  connectionStatus: "online" | "offline";
  version?: string;
};

type MonitorTab = "nodes" | "tunnels";

const formatBytesPerSecond = (bytesPerSecond: number): string => {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return "0 B/s";

  const k = 1024;
  const sizes = ["B/s", "KB/s", "MB/s", "GB/s", "TB/s"];
  const i = Math.floor(Math.log(bytesPerSecond) / Math.log(k));

  return `${parseFloat((bytesPerSecond / Math.pow(k, i)).toFixed(2))} ${sizes[i]}`;
};

export default function MonitorPage() {
  const [nodes, setNodes] = useState<MonitorNodeApiItem[]>([]);
  const [nodesLoading, setNodesLoading] = useState(false);
  const [nodesError, setNodesError] = useState<string | null>(null);
  const [viewMode, setViewMode] = useState<"list" | "grid">("list");
  const [activeTab, setActiveTab] = useState<MonitorTab>("nodes");

  const realtimeNodeStatusRef = useRef(new Map<number, { status: number }>());
  const nodesRequestIdRef = useRef(0);
  const [realtimeNodeMetrics, setRealtimeNodeMetrics] = useState<
    Record<number, RealtimeNodeMetric & { summaryValid: boolean }>
  >({});

  const updateNodeStatus = useCallback((nodeId: number, status: number) => {
    realtimeNodeStatusRef.current.set(nodeId, { status });
    setNodes((prev) =>
      prev.map((node) =>
        Number(node.id) === nodeId ? { ...node, status } : node,
      ),
    );
  }, []);

  const handleRealtimeMessage = useCallback(
    (message: any) => {
      const nodeId = Number(message?.id ?? 0);

      if (!nodeId || Number.isNaN(nodeId)) return;

      const type = String(message?.type ?? "");
      const payload = message?.data;

      if (type === "status") {
        updateNodeStatus(nodeId, Number(payload) === 1 ? 1 : 0);

        return;
      }

      if (type === "info") {
        updateNodeStatus(nodeId, 1);

        return;
      }

      if (type === "metric") {
        let raw = payload;

        if (typeof raw === "string") {
          try {
            raw = JSON.parse(raw);
          } catch {
            return;
          }
        }
        if (!raw || typeof raw !== "object") return;
        const metric = raw as Record<string, unknown>;
        const receivedAt = Date.now();
        const incomingUptime = Number(metric.uptime ?? 0);

        const summaryValid = [
          metric.cpuUsage ?? metric.cpu_usage,
          metric.tcpConns ?? metric.tcp_conns,
          metric.udpConns ?? metric.udp_conns,
          metric.netInSpeed ?? metric.net_in_speed,
          metric.netOutSpeed ?? metric.net_out_speed,
        ].every(
          (v) =>
            (typeof v === "number" ||
              (typeof v === "string" && v.trim() !== "")) &&
            Number.isFinite(Number(v)),
        );

        setRealtimeNodeMetrics((prev) => ({
          ...prev,
          [nodeId]: {
            receivedAt,
            summaryValid,
            cpuUsage: Number(metric.cpuUsage ?? metric.cpu_usage ?? 0),
            memoryUsage: Number(metric.memoryUsage ?? metric.memory_usage ?? 0),
            diskUsage: Number(metric.diskUsage ?? metric.disk_usage ?? 0),
            netInBytes: Number(metric.netInBytes ?? metric.bytes_received ?? 0),
            netOutBytes: Number(
              metric.netOutBytes ?? metric.bytes_transmitted ?? 0,
            ),
            netInSpeed: Number(metric.netInSpeed ?? metric.net_in_speed ?? 0),
            netOutSpeed: Number(
              metric.netOutSpeed ?? metric.net_out_speed ?? 0,
            ),
            load1: Number(metric.load1 ?? 0),
            load5: Number(metric.load5 ?? 0),
            load15: Number(metric.load15 ?? 0),
            tcpConns: Number(metric.tcpConns ?? metric.tcp_conns ?? 0),
            udpConns: Number(metric.udpConns ?? metric.udp_conns ?? 0),
            uptime: incomingUptime || prev[nodeId]?.uptime || 0,
          },
        }));
        updateNodeStatus(nodeId, 1);
      }
    },
    [updateNodeStatus],
  );

  const { wsConnected, wsConnecting } = useNodeRealtime({
    onMessage: handleRealtimeMessage,
    enabled: true,
  });

  const loadNodes = useCallback(async (options?: { silent?: boolean }) => {
    const silent = options?.silent ?? false;
    const requestId = ++nodesRequestIdRef.current;
    const statusAtRequest = new Map(realtimeNodeStatusRef.current);

    if (!silent) setNodesLoading(true);
    try {
      const response = await getMonitorNodes();

      // A newer refresh or poll owns the page state, even if it finishes first.
      if (requestId !== nodesRequestIdRef.current) return;

      if (response.code === 0 && Array.isArray(response.data)) {
        setNodesError(null);
        // A fresh snapshot repairs missed WS events. Events received while the
        // request was in flight are newer than that snapshot and must win.
        setNodes(
          response.data.map((node) => {
            const nodeId = Number(node.id);
            const latest = realtimeNodeStatusRef.current.get(nodeId);

            return latest && latest !== statusAtRequest.get(nodeId)
              ? { ...node, status: latest.status }
              : node;
          }),
        );

        return;
      }

      if (response.code === 403) {
        setNodes([]);
        setNodesError(response.msg || "暂无监控权限，请联系管理员授权");

        return;
      }

      if (!silent) toast.error(response.msg || "加载节点失败");
    } catch {
      if (requestId === nodesRequestIdRef.current && !silent) {
        toast.error("加载节点失败");
      }
    } finally {
      // A silent poll may supersede a foreground refresh that showed loading.
      if (requestId === nodesRequestIdRef.current) setNodesLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadNodes();

    return () => {
      nodesRequestIdRef.current += 1;
    };
  }, [loadNodes]);

  const pollNodes = useCallback(() => {
    void loadNodes({ silent: true });
  }, [loadNodes]);

  useVisibleInterval(pollNodes, 30_000);

  const nodeMap = useMemo(() => {
    const list: MonitorNode[] = nodes
      .filter((n) => Number(n.id) > 0)
      .map((n) => ({
        id: Number(n.id),
        name: String(n.name ?? ""),
        connectionStatus: n.status === 1 ? "online" : "offline",
        version: n.version,
      }));

    return new Map<number, MonitorNode>(list.map((n) => [n.id, n]));
  }, [nodes]);

  const [summaryNow, setSummaryNow] = useState(Date.now);

  useEffect(() => {
    const timer = window.setInterval(() => setSummaryNow(Date.now()), 10000);

    return () => window.clearInterval(timer);
  }, []);
  const aggregateMetrics = summarizeNodes(
    nodeMap.values(),
    realtimeNodeMetrics,
    Date.now(),
    wsConnected,
  );
  const summaryCards = [
    {
      label: "平均 CPU 使用率",
      value:
        aggregateMetrics.avgCpu === null
          ? "—"
          : `${aggregateMetrics.avgCpu.toFixed(1)}%`,
      note: "有效节点平均值",
    },
    {
      label: "TCP / UDP 连接数",
      value:
        aggregateMetrics.totalConns === null
          ? "—"
          : aggregateMetrics.totalConns.toLocaleString(),
      note: "节点连接数合计，非独立客户数",
    },
    {
      label: "实时双向带宽",
      value:
        aggregateMetrics.totalBandwidth === null
          ? "—"
          : formatBytesPerSecond(aggregateMetrics.totalBandwidth),
      note: "节点网卡速率合计，多跳可能重复计量",
    },
  ];

  return (
    <AnimatedPage className="px-3 lg:px-6 py-8">
      <div
        className="mb-6 grid grid-cols-1 gap-3 md:grid-cols-3"
        data-refresh-time={summaryNow}
      >
        {summaryCards.map((item) => (
          <div
            key={item.label}
            className="rounded-2xl border border-default-200 bg-content1 p-5"
          >
            <p className="text-sm font-medium text-default-600">{item.label}</p>
            <p className="my-3 text-3xl font-semibold tracking-tight tabular-nums text-foreground">
              {item.value}
            </p>
            <p className="text-xs text-default-500">{item.note}</p>
            <p className="mt-2 text-xs text-default-500">
              有效数据 {aggregateMetrics.sampled}/{aggregateMetrics.online}{" "}
              台在线节点{!wsConnected ? " · 实时连接断开" : ""}
            </p>
          </div>
        ))}
      </div>
      {getAdminFlag() && (
        <>
          <PlusAlertThresholds />
          <PlusNodeThresholds />
          <PlusNotifications />
          <PlusWeightObserve />
        </>
      )}
      <PlusAlertCenter />
      <PlusIncidentHistory />
      <div className="mb-6 space-y-3">
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0">
            <h2 className="text-xl font-semibold truncate">监控面板</h2>
          </div>
          <div className="flex items-center gap-2">
            <Button
              isIconOnly
              size="sm"
              variant="flat"
              onPress={() => setViewMode(viewMode === "list" ? "grid" : "list")}
            >
              {viewMode === "list" ? (
                <LayoutGrid className="w-4 h-4" />
              ) : (
                <List className="w-4 h-4" />
              )}
            </Button>
            {activeTab === "nodes" && (
              <Button
                isLoading={nodesLoading}
                size="sm"
                variant="flat"
                onPress={() => loadNodes()}
              >
                <RefreshCw className="w-4 h-4 mr-1" />
                刷新节点
              </Button>
            )}
          </div>
        </div>

        {/* Tab Switcher */}
        <div className="flex items-center gap-1 p-1 rounded-xl bg-default-100 border border-divider w-fit">
          <button
            className={`flex items-center gap-1.5 px-5 py-2 rounded-xl text-sm font-semibold transition-all duration-200 ${
              activeTab === "nodes"
                ? "bg-content1 dark:bg-default-200 shadow-sm text-foreground"
                : "text-default-500 hover:text-foreground"
            }`}
            onClick={() => setActiveTab("nodes")}
          >
            <Server className="w-4 h-4" />
            节点
          </button>
          <button
            className={`flex items-center gap-1.5 px-5 py-2 rounded-xl text-sm font-semibold transition-all duration-200 ${
              activeTab === "tunnels"
                ? "bg-content1 dark:bg-default-200 shadow-sm text-foreground"
                : "text-default-500 hover:text-foreground"
            }`}
            onClick={() => setActiveTab("tunnels")}
          >
            <ArrowRightLeft className="w-4 h-4" />
            隧道
          </button>
        </div>

        {nodesError && activeTab === "nodes" ? (
          <Card>
            <CardHeader>
              <h3 className="text-sm font-semibold">节点列表</h3>
            </CardHeader>
            <CardBody>
              <div className="text-sm text-default-600">{nodesError}</div>
            </CardBody>
          </Card>
        ) : null}
      </div>

      {activeTab === "nodes" ? (
        <MonitorView
          nodeMap={nodeMap}
          realtimeNodeMetrics={realtimeNodeMetrics}
          viewMode={viewMode}
          wsConnected={wsConnected}
          wsConnecting={wsConnecting}
        />
      ) : (
        <TunnelMonitorView viewMode={viewMode} />
      )}
    </AnimatedPage>
  );
}
