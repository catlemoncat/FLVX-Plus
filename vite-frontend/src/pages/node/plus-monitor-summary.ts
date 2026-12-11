export type SummaryNode = { id: number; connectionStatus: string };
export type SummaryMetric = {
  receivedAt: number;
  summaryValid?: boolean;
  cpuUsage: number;
  tcpConns: number;
  udpConns: number;
  netInSpeed: number;
  netOutSpeed: number;
};
export function summarizeNodes(
  nodes: Iterable<SummaryNode>,
  metrics: Record<number, SummaryMetric>,
  now: number,
  connected: boolean,
) {
  let online = 0,
    sampled = 0,
    cpu = 0,
    totalConns = 0,
    totalBandwidth = 0;

  for (const node of nodes) {
    if (node.connectionStatus !== "online") continue;
    online++;
    const m = metrics[node.id];

    if (
      !connected ||
      !m ||
      m.summaryValid === false ||
      !Number.isFinite(m.receivedAt) ||
      m.receivedAt <= 0 ||
      now - m.receivedAt > 120000 ||
      m.receivedAt > now
    )
      continue;
    if (
      !Number.isFinite(m.cpuUsage) ||
      m.cpuUsage < 0 ||
      m.cpuUsage > 100 ||
      ![m.tcpConns, m.udpConns, m.netInSpeed, m.netOutSpeed].every(
        (n) => Number.isFinite(n) && n >= 0,
      )
    )
      continue;
    sampled++;
    cpu += m.cpuUsage;
    totalConns += m.tcpConns + m.udpConns;
    totalBandwidth += m.netInSpeed + m.netOutSpeed;
  }

  return {
    online,
    sampled,
    avgCpu: sampled ? cpu / sampled : null,
    totalConns: sampled ? totalConns : null,
    totalBandwidth: sampled ? totalBandwidth : null,
  };
}
