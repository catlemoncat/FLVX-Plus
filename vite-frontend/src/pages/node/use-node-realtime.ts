import { useCallback, useEffect, useRef, useState } from "react";
import axios from "axios";

import { isTokenValid } from "@/utils/jwt";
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

// Close codes that mean "the server refused this credential": retrying with
// the same token cannot succeed. 1008 is the standard policy-violation code;
// 4401/4403 are the conventional application codes for unauthorized/forbidden.
// (The backend currently rejects before the upgrade with HTTP 403, which the
// browser reports as 1006; the token check below covers that path.)
const AUTH_REJECTED_CLOSE_CODES = new Set([1008, 4401, 4403]);

// The JWT is sent as a WebSocket subprotocol entry ("flvx-token.<jwt>") that the
// backend reads and answers with "flvx-auth". Browsers cannot set headers on a
// WebSocket handshake, and putting the token in the URL leaks it into proxy
// access logs.
const WS_AUTH_SUBPROTOCOL = "flvx-auth";
const WS_TOKEN_SUBPROTOCOL_PREFIX = "flvx-token.";

/**
 * Builds an absolute ws(s):// URL for the realtime feed from the axios base
 * URL. The base is usually the relative "/api/v1/" (nginx proxies the socket
 * on the same origin), so it is resolved against the current page first; a
 * WebView may have set an absolute http(s) base pointing at another host.
 */
const getRealtimeWsUrl = (): string => {
  const baseUrl =
    axios.defaults.baseURL ||
    (import.meta.env.VITE_API_BASE
      ? `${import.meta.env.VITE_API_BASE}/api/v1/`
      : "/api/v1/");
  const resolved = new URL(baseUrl, window.location.href);

  resolved.protocol = resolved.protocol === "https:" ? "wss:" : "ws:";
  resolved.pathname =
    resolved.pathname.replace(/\/api\/v1\/?$/, "").replace(/\/+$/, "") +
    "/system-info";
  resolved.search = "?type=0";
  resolved.hash = "";

  return resolved.toString();
};

const getUsableToken = (): string | null => {
  const token = getToken();

  return token && isTokenValid(token) ? token : null;
};

const getRealtimeWsProtocols = (token: string): string[] => [
  WS_AUTH_SUBPROTOCOL,
  `${WS_TOKEN_SUBPROTOCOL_PREFIX}${token}`,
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

    // No valid session: the handshake would be refused and the app is about
    // to redirect to the login page anyway. Do not open or schedule anything.
    const token = getUsableToken();

    if (!token) {
      setWsConnected(false);
      setWsConnecting(false);
      setUsingPollingFallback(false);

      return;
    }

    try {
      setWsConnecting(true);
      websocketRef.current = new WebSocket(
        getRealtimeWsUrl(),
        getRealtimeWsProtocols(token),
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

      websocketRef.current.onclose = (event) => {
        websocketRef.current = null;
        setWsConnected(false);
        setWsConnecting(false);

        if (!enabled) {
          return;
        }

        // Stop retrying once the credential is gone or was rejected: every
        // further attempt would fail the same way and only add log noise.
        if (AUTH_REJECTED_CLOSE_CODES.has(event.code) || !getUsableToken()) {
          setUsingPollingFallback(false);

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
