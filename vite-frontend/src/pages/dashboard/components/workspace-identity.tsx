import { useEffect, useRef, useState } from "react";
import { LayoutDashboard, Pencil, ImagePlus } from "lucide-react";
import toast from "react-hot-toast";

import { Button } from "@/shadcn-bridge/heroui/button";
import { Input } from "@/shadcn-bridge/heroui/input";
import {
  loadWorkspace,
  saveWorkspace,
  resetWorkspace,
  rasterizeEmblem,
  WORKSPACE_DEFAULT,
  type WorkspacePreferences,
} from "@/utils/workspace-preferences";

export function WorkspaceIdentity({ account }: { account: string }) {
  const [saved, setSaved] = useState<WorkspacePreferences>(() => {
    try {
      return loadWorkspace(account, window.localStorage);
    } catch {
      return { ...WORKSPACE_DEFAULT };
    }
  });
  const [draft, setDraft] = useState(saved);
  const [editing, setEditing] = useState(false);
  const [processing, setProcessing] = useState(false);
  const request = useRef(0);
  const fileInput = useRef<HTMLInputElement>(null);

  useEffect(
    () => () => {
      request.current++;
    },
    [],
  );
  const cancel = () => {
    request.current++;
    setProcessing(false);
    setDraft(saved);
    setEditing(false);
  };
  const upload = async (file: File) => {
    const id = ++request.current;

    setProcessing(true);
    try {
      const emblem = await rasterizeEmblem(file);

      if (request.current === id) setDraft((p) => ({ ...p, emblem }));
    } catch (error) {
      if (request.current === id)
        toast.error(error instanceof Error ? error.message : "图片处理失败");
    } finally {
      if (request.current === id) setProcessing(false);
    }
  };
  const save = () => {
    try {
      const next = saveWorkspace(account, draft, window.localStorage);

      setSaved(next);
      setDraft(next);
      setEditing(false);
      toast.success("工作台名片已保存");
    } catch {
      toast.error("浏览器存储不可用，未保存");
    }
  };
  const reset = () => {
    try {
      request.current++;
      setProcessing(false);
      const next = resetWorkspace(account, window.localStorage);

      setSaved(next);
      setDraft(next);
      setEditing(false);
      toast.success("已恢复默认名片");
    } catch {
      toast.error("无法清除浏览器设置");
    }
  };
  const display = editing ? draft : saved;

  return (
    <section
      aria-label="个人工作台名片"
      className="mb-5 rounded-2xl border border-default-200 bg-content1 p-4 sm:p-5 shadow-sm"
    >
      <div className="flex items-center gap-4 flex-wrap">
        <div className="w-14 h-14 rounded-2xl bg-primary/10 text-primary grid place-items-center overflow-hidden shrink-0">
          {display.emblem ? (
            <img
              alt="工作台图标"
              className="w-full h-full object-contain"
              src={display.emblem}
            />
          ) : (
            <LayoutDashboard size={26} />
          )}
        </div>
        <div className="flex-1 min-w-0">
          <p className="text-xs text-default-500">个人工作台 · 仅当前浏览器</p>
          <h2 className="text-lg font-semibold break-words mt-1">
            {display.name || WORKSPACE_DEFAULT.name}
          </h2>
        </div>
        {!editing && (
          <Button
            startContent={<Pencil size={15} />}
            variant="bordered"
            onPress={() => {
              setDraft(saved);
              setEditing(true);
            }}
          >
            编辑名片
          </Button>
        )}
      </div>
      {editing && (
        <div className="mt-4 border-t border-default-200 pt-4 grid gap-4">
          <Input
            description="最多显示 40 个字符；此设置不会更改系统产品名称。"
            label="工作台名称"
            maxLength={80}
            value={draft.name}
            variant="bordered"
            onChange={(e) => setDraft((p) => ({ ...p, name: e.target.value }))}
          />
          <input
            ref={fileInput}
            accept="image/png,image/jpeg,image/webp"
            aria-label="上传工作台图标"
            className="sr-only"
            type="file"
            onChange={(e) => {
              const file = e.target.files?.[0];

              if (file) void upload(file);
              e.target.value = "";
            }}
          />
          <div className="flex flex-wrap gap-2">
            <Button
              disabled={processing}
              isLoading={processing}
              startContent={<ImagePlus size={16} />}
              variant="bordered"
              onPress={() => fileInput.current?.click()}
            >
              选择 Logo 图片
            </Button>
            <Button
              disabled={processing}
              variant="light"
              onPress={() => setDraft((p) => ({ ...p, emblem: "" }))}
            >
              移除图片
            </Button>
          </div>
          <p className="text-xs text-default-500">
            PNG/JPG/WebP，最大 1MB。本地转换为 128×128
            PNG；不上传服务器，不影响其他用户、登录页或上游品牌。
          </p>
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="light" onPress={reset}>
              恢复默认
            </Button>
            <Button variant="bordered" onPress={cancel}>
              取消
            </Button>
            <Button color="primary" disabled={processing} onPress={save}>
              保存设置
            </Button>
          </div>
        </div>
      )}
    </section>
  );
}
