import { useCallback, useEffect, useRef, useState } from "react";
import axios from "axios";

import { getToken } from "@/utils/session";

interface NodeRealtimeMessage {
  id?: string | number;
  type?: string;
  data?: unknown;
  message?: string;
}

interface UseNodeRealtimeOptions {
  onMessage: (message: NodeRealtimeMessage) => void;
  enabled?: boolean;
}

const MAX_STANDARD_RECONNECT_ATTEMPTS = 5;
const STANDARD_RECONNECT_DELAY_MS = 3000;
const MAX_STANDARD_RECONNECT_DELAY_MS = 15000;
const FALLBACK_RECONNECT_DELAY_MS = 30000;

// The JWT is sent as a WebSocket subprotocol entry ("flvx-token.<jwt>") that the
// backend reads and answers with "flvx-auth". Browsers cannot set headers on a
// WebSocket handshake, and putting the token in the URL leaks it into proxy
// access logs.
const WS_AUTH_SUBPROTOCOL = "flvx-auth";
const WS_TOKEN_SUBPROTOCOL_PREFIX = "flvx-token.";

const getRealtimeWsUrl = (): string => {
  const baseUrl =
    axios.defaults.baseURL ||
    (import.meta.env.VITE_API_BASE
      ? `${import.meta.env.VITE_API_BASE}/api/v1/`
      : "/api/v1/");

  return (
    baseUrl.replace(/^http/, "ws").replace(/\/api\/v1\/$/, "") +
    "/system-info?type=0"
  );
};

const getRealtimeWsProtocols = (): string[] => [
  WS_AUTH_SUBPROTOCOL,
  `${WS_TOKEN_SUBPROTOCOL_PREFIX}${getToken() || ""}`,
];

export const useNodeRealtime = ({
  onMessage,
  enabled = true,
}: UseNodeRealtimeOptions) => {
  const [wsConnected, setWsConnected] = useState(false);
  const [wsConnecting, setWsConnecting] = useState(false);
  const [usingPollingFallback, setUsingPollingFallback] = useState(false);

  const websocketRef = useRef<WebSocket | null>(null);
  const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const reconnectAttemptsRef = useRef(0);
  const onMessageRef = useRef(onMessage);

  useEffect(() => {
    onMessageRef.current = onMessage;
  }, [onMessage]);

  const clearReconnectTimer = useCallback(() => {
    if (reconnectTimerRef.current) {
      clearTimeout(reconnectTimerRef.current);
      reconnectTimerRef.current = null;
    }
  }, []);

  const disconnect = useCallback(() => {
    clearReconnectTimer();
    reconnectAttemptsRef.current = 0;
    setWsConnected(false);
    setWsConnecting(false);
    setUsingPollingFallback(false);

    if (!websocketRef.current) {
      return;
    }

    websocketRef.current.onopen = null;
    websocketRef.current.onmessage = null;
    websocketRef.current.onerror = null;
    websocketRef.current.onclose = null;

    if (
      websocketRef.current.readyState === WebSocket.OPEN ||
      websocketRef.current.readyState === WebSocket.CONNECTING
    ) {
      websocketRef.current.close();
    }

    websocketRef.current = null;
  }, [clearReconnectTimer]);

  const connect = useCallback(() => {
    if (!enabled) {
      return;
    }

    // A manual reconnect during the backoff wait must cancel the queued one,
    // otherwise two timers race and one can fire after unmount.
    clearReconnectTimer();

    if (
      websocketRef.current &&
      (websocketRef.current.readyState === WebSocket.OPEN ||
        websocketRef.current.readyState === WebSocket.CONNECTING)
    ) {
      return;
    }

    if (websocketRef.current) {
      disconnect();
    }

    try {
      setWsConnecting(true);
      websocketRef.current = new WebSocket(
        getRealtimeWsUrl(),
        getRealtimeWsProtocols(),
      );

      websocketRef.current.onopen = () => {
        reconnectAttemptsRef.current = 0;
        setWsConnected(true);
        setWsConnecting(false);
        setUsingPollingFallback(false);
      };

      websocketRef.current.onmessage = (event) => {
        try {
          const parsed = JSON.parse(event.data);

          if (parsed && typeof parsed === "object") {
            onMessageRef.current(parsed as NodeRealtimeMessage);
          }
        } catch {}
      };

      websocketRef.current.onerror = () => {};

      websocketRef.current.onclose = () => {
        websocketRef.current = null;
        setWsConnected(false);
        setWsConnecting(false);

        if (!enabled) {
          return;
        }

        reconnectAttemptsRef.current += 1;
        const exhaustedStandardRetries =
          reconnectAttemptsRef.current >= MAX_STANDARD_RECONNECT_ATTEMPTS;

        setUsingPollingFallback(exhaustedStandardRetries);

        const reconnectDelay = exhaustedStandardRetries
          ? FALLBACK_RECONNECT_DELAY_MS
          : Math.min(
              STANDARD_RECONNECT_DELAY_MS * reconnectAttemptsRef.current,
              MAX_STANDARD_RECONNECT_DELAY_MS,
            );

        reconnectTimerRef.current = setTimeout(() => {
          reconnectTimerRef.current = null;
          connect();
        }, reconnectDelay);
      };
    } catch {
      // The constructor itself threw (malformed URL, mixed-content block, CSP):
      // no close event will ever follow, so without this branch the page would
      // sit with neither live data nor polling. Treat it like an exhausted
      // reconnect: switch to polling and try the socket again later.
      websocketRef.current = null;
      setWsConnected(false);
      setWsConnecting(false);
      setUsingPollingFallback(true);
      reconnectTimerRef.current = setTimeout(() => {
        reconnectTimerRef.current = null;
        connect();
      }, FALLBACK_RECONNECT_DELAY_MS);
    }
  }, [clearReconnectTimer, disconnect, enabled]);

  useEffect(() => {
    if (!enabled) {
      return;
    }

    connect();

    return () => {
      disconnect();
    };
  }, [connect, disconnect, enabled]);

  return {
    wsConnected,
    wsConnecting,
    usingPollingFallback,
    reconnectRealtime: connect,
    disconnectRealtime: disconnect,
  };
};
