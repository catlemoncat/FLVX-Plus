import { useEffect, useState, useRef } from "react";

import Network from "@/api/network";
import { rasterizeEmblem } from "@/utils/workspace-preferences";
type Brand = { name: string; emblem: string };
const empty = { name: "", emblem: "" };
const valid = (v: Brand) =>
  typeof v.name === "string" &&
  typeof v.emblem === "string" &&
  v.emblem.length <= 220000 &&
  (!v.emblem ||
    /^data:image\/png;base64,iVBORw0KGgo[A-Za-z0-9+/]*={0,2}$/.test(v.emblem));

export function SharedWorkspaceBadge() {
  const [b, setB] = useState<Brand>(empty);

  useEffect(() => {
    let active = true;
    let seq = 0;
    const load = () => {
      const id = ++seq;

      void Network.get<Brand>("/public/plus-workspace")
        .then((r) => {
          if (active && id === seq && r.code === 0 && r.data && valid(r.data))
            setB(r.data);
        })
        .catch(() => {});
    };

    load();
    window.addEventListener("plusWorkspaceChanged", load);

    return () => {
      active = false;
      window.removeEventListener("plusWorkspaceChanged", load);
    };
  }, []);

  return b.name ? (
    <span
      className="inline-flex items-center gap-1.5 max-w-full min-w-0"
      title={b.name}
    >
      {b.emblem && (
        <img
          alt=""
          className="h-6 w-6 rounded-md object-contain shrink-0"
          src={b.emblem}
        />
      )}
      <span className="truncate text-xs font-medium">{b.name}</span>
    </span>
  ) : null;
}
export function SharedWorkspaceSettings() {
  const [b, setB] = useState<Brand>(empty),
    [ready, setReady] = useState(false),
    [busy, setBusy] = useState(false),
    [msg, setMsg] = useState("");
  const flight = useRef(false),
    mounted = useRef(false);

  useEffect(() => {
    mounted.current = true;
    void Network.get<Brand>("/system/plus-workspace")
      .then((r) => {
        if (mounted.current && r.code === 0 && r.data && valid(r.data)) {
          setB(r.data);
          setReady(true);
        } else if (mounted.current) setMsg(r.msg || "读取失败");
      })
      .catch(() => {
        if (mounted.current) setMsg("读取失败");
      });

    return () => {
      mounted.current = false;
    };
  }, []);
  async function save(v: Brand) {
    if (!ready || flight.current) return;
    flight.current = true;
    setBusy(true);
    try {
      const r = await Network.post<Brand>("/system/plus-workspace", v);

      if (!mounted.current) return;
      if (r.code === 0 && r.data && valid(r.data)) {
        setB(r.data);
        setMsg("已保存，登录页和工作区显示共享标识。");
        window.dispatchEvent(new Event("plusWorkspaceChanged"));
      } else setMsg(r.msg || "保存失败");
    } catch {
      if (mounted.current) setMsg("保存失败");
    } finally {
      flight.current = false;
      if (mounted.current) setBusy(false);
    }
  }

  return (
    <section className="rounded-2xl border border-default-200 bg-content1 p-5 space-y-3">
      <h2 className="font-semibold">共享工作区标识</h2>
      <p className="text-sm text-default-500">
        所有设备共享工作区名称及图标。它是显示在站点名称旁的附加标识，与下方「品牌设置」互不影响。登录前可见，不要填写敏感信息。
      </p>
      <label className="block text-sm">
        工作区名称
        <input
          className="mt-1 w-full rounded-lg border border-default-200 bg-content1 p-2"
          disabled={!ready || busy}
          maxLength={80}
          value={b.name}
          onChange={(e) =>
            setB({
              ...b,
              name: Array.from(e.target.value).slice(0, 40).join(""),
            })
          }
        />
      </label>
      {b.emblem && (
        <img
          alt="工作区图标预览"
          className="h-16 w-16 rounded-xl object-contain"
          src={b.emblem}
        />
      )}
      <input
        accept="image/png,image/jpeg,image/webp"
        disabled={!ready || busy}
        type="file"
        onChange={async (e) => {
          const f = e.target.files?.[0];

          e.target.value = "";
          if (!f || flight.current) return;
          flight.current = true;
          setBusy(true);
          try {
            const emblem = await rasterizeEmblem(f);

            if (mounted.current) setB((old) => ({ ...old, emblem }));
          } catch {
            if (mounted.current) setMsg("图标处理失败");
          } finally {
            flight.current = false;
            if (mounted.current) setBusy(false);
          }
        }}
      />
      <div className="flex flex-wrap gap-2">
        <button
          className="rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50"
          disabled={!ready || busy || (!b.name.trim() && !!b.emblem)}
          type="button"
          onClick={() => void save(b)}
        >
          保存共享标识
        </button>
        <button
          className="rounded-lg border border-default-200 px-4 py-2 text-sm disabled:opacity-50"
          disabled={!ready || busy}
          type="button"
          onClick={() => void save(empty)}
        >
          清除共享标识
        </button>
      </div>
      {msg && (
        <p className="text-sm text-default-600" role="status">
          {msg}
        </p>
      )}
    </section>
  );
}
