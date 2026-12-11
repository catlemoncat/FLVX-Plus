import { useEffect, useRef } from "react";

interface UseVisibleIntervalOptions {
  /** Pause the timer entirely (e.g. while a WebSocket feed is live). */
  enabled?: boolean;
  /** Run the callback as soon as the tab becomes visible again (default true). */
  refreshOnVisible?: boolean;
}

/**
 * setInterval that only fires while the document is visible.
 *
 * A background tab keeps every polling page alive otherwise: five pages open
 * in a day add up to tens of thousands of requests for data nobody is looking
 * at. Ticks are skipped while hidden and one catch-up run happens when the tab
 * is shown again, so the view is never stale on return.
 */
export function useVisibleInterval(
  callback: () => void,
  delayMs: number,
  { enabled = true, refreshOnVisible = true }: UseVisibleIntervalOptions = {},
): void {
  const callbackRef = useRef(callback);

  useEffect(() => {
    callbackRef.current = callback;
  }, [callback]);

  useEffect(() => {
    if (!enabled || typeof window === "undefined") {
      return;
    }

    const isVisible = () =>
      typeof document === "undefined" || document.visibilityState !== "hidden";

    const timer = window.setInterval(() => {
      if (isVisible()) {
        callbackRef.current();
      }
    }, delayMs);

    const onVisibilityChange = () => {
      if (refreshOnVisible && isVisible()) {
        callbackRef.current();
      }
    };

    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", onVisibilityChange);
    }

    return () => {
      window.clearInterval(timer);
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisibilityChange);
      }
    };
  }, [delayMs, enabled, refreshOnVisible]);
}
