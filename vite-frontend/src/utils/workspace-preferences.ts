/** Personal, per-browser workspace identity, separate from product white-label configuration. */
export type WorkspacePreferences = { name: string; emblem: string };
export const WORKSPACE_DEFAULT: WorkspacePreferences = {
  name: "我的网络工作台",
  emblem: "",
};
const keyFor = (account: string) =>
  `flvx.plus.workspace.v1.${encodeURIComponent(account)}`;
const maxEmblemLength = 220_000;

export function normalizeWorkspace(value: unknown): WorkspacePreferences {
  if (!value || typeof value !== "object") return { ...WORKSPACE_DEFAULT };
  const data = value as Record<string, unknown>;
  const name =
    typeof data.name === "string"
      ? Array.from(data.name.trim().replace(/[\u0000-\u001f\u007f]/g, ""))
          .slice(0, 40)
          .join("")
      : "";
  const emblem =
    typeof data.emblem === "string" &&
    data.emblem.length <= maxEmblemLength &&
    /^data:image\/png;base64,iVBORw0KGgo[A-Za-z0-9+/]*={0,2}$/.test(data.emblem)
      ? data.emblem
      : "";

  return { name: name || WORKSPACE_DEFAULT.name, emblem };
}
export function loadWorkspace(
  account: string,
  storage: Pick<Storage, "getItem">,
): WorkspacePreferences {
  try {
    return normalizeWorkspace(
      JSON.parse(storage.getItem(keyFor(account)) || "null"),
    );
  } catch {
    return { ...WORKSPACE_DEFAULT };
  }
}
export function saveWorkspace(
  account: string,
  value: WorkspacePreferences,
  storage: Pick<Storage, "setItem">,
): WorkspacePreferences {
  const normalized = normalizeWorkspace(value);

  storage.setItem(keyFor(account), JSON.stringify(normalized));

  return normalized;
}
export function resetWorkspace(
  account: string,
  storage: Pick<Storage, "removeItem">,
): WorkspacePreferences {
  storage.removeItem(keyFor(account));

  return { ...WORKSPACE_DEFAULT };
}
/** Rasterize local uploads so SVG, remote URLs and arbitrary HTML are never stored. */
export async function rasterizeEmblem(file: File): Promise<string> {
  if (
    !/^(image\/png|image\/jpeg|image\/webp)$/.test(file.type) ||
    file.size > 1024 * 1024 ||
    file.size === 0
  )
    throw new Error("请选择 1MB 以内的 PNG、JPG 或 WebP 图片");
  const bitmap = await createImageBitmap(file);

  try {
    if (
      bitmap.width > 4096 ||
      bitmap.height > 4096 ||
      bitmap.width < 1 ||
      bitmap.height < 1
    )
      throw new Error("图片尺寸不支持");
    const canvas = document.createElement("canvas");

    canvas.width = 128;
    canvas.height = 128;
    const ctx = canvas.getContext("2d");

    if (!ctx) throw new Error("无法处理图片");
    const scale = Math.min(128 / bitmap.width, 128 / bitmap.height);
    const w = Math.max(1, Math.round(bitmap.width * scale)),
      h = Math.max(1, Math.round(bitmap.height * scale));

    ctx.drawImage(bitmap, (128 - w) / 2, (128 - h) / 2, w, h);
    const encoded = normalizeWorkspace({
      emblem: canvas.toDataURL("image/png"),
    }).emblem;

    if (!encoded) throw new Error("图片处理失败");

    return encoded;
  } finally {
    bitmap.close();
  }
}
