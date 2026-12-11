import { useEffect, useRef } from "react";
import { useSearchParams } from "react-router-dom";

export type FocusAction = "edit" | "diagnose";

/** 生成深链：`/tunnel?focus=3&action=edit`，目标页加载完数据后会自动打开对应弹窗。 */
export function focusLink(path: string, id: number, action: FocusAction) {
  return `${path}?focus=${id}&action=${action}`;
}

/**
 * 读取 URL 中的 `focus` / `action` 参数：等列表加载完成后，对目标项执行一次对应操作
 * （例如打开编辑或诊断弹窗），然后清掉参数，刷新页面时不会重复触发。
 */
export function useFocusAction<T extends { id: number }>(
  items: T[],
  ready: boolean,
  handlers: Partial<Record<FocusAction, (item: T) => void>>,
) {
  const [searchParams, setSearchParams] = useSearchParams();
  const handledRef = useRef<string | null>(null);
  const handlersRef = useRef(handlers);

  handlersRef.current = handlers;

  const focus = searchParams.get("focus");
  const action = searchParams.get("action") as FocusAction | null;

  useEffect(() => {
    if (!focus || !action || !ready) return;
    const signature = `${focus}:${action}`;

    if (handledRef.current === signature) return;
    const item = items.find((entry) => String(entry.id) === focus);
    const handler = handlersRef.current[action];

    if (!item || !handler) {
      // 数据已加载但找不到目标（可能已被删除），直接清掉参数
      if (items.length) {
        handledRef.current = signature;
        setSearchParams({}, { replace: true });
      }

      return;
    }
    handledRef.current = signature;
    setSearchParams({}, { replace: true });
    handler(item);
  }, [focus, action, ready, items, setSearchParams]);
}
