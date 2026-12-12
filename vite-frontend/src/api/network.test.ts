import axios from "axios";
import { afterEach, describe, expect, it, vi } from "vitest";

// network.ts 在模块加载时就会读取 window 和面板地址，这里不依赖 DOM 环境。
vi.hoisted(() => {
  vi.stubGlobal("window", { location: { pathname: "/", href: "" } });
});

vi.mock("@/utils/panel", () => ({
  getPanelAddresses: vi.fn(),
  isWebViewFunc: () => false,
}));

vi.mock("@/utils/session", () => ({
  clearSession: vi.fn(),
  getToken: () => "jwt",
}));

import Network from "./network";

function axiosError(status: number, data: unknown) {
  const err = new axios.AxiosError("Request failed", String(status));

  err.response = {
    status,
    statusText: "",
    headers: {},
    config: {} as never,
    data,
  };

  return err;
}

describe("Network error envelopes", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("keeps the backend envelope when the status is 403", async () => {
    vi.spyOn(axios, "post").mockRejectedValueOnce(
      axiosError(403, { code: 403, msg: "权限不足", ts: 1 }),
    );

    const res = await Network.post("/monitor/permission/list");

    expect(res.code).toBe(403);
    expect(res.msg).toBe("权限不足");
    expect(res.transportError).toBeUndefined();
  });

  it("still reports a real 401 as an expired token", async () => {
    vi.spyOn(axios, "get").mockRejectedValueOnce(
      axiosError(401, { code: 401, msg: "未登录或token已过期", ts: 1 }),
    );

    const res = await Network.get("/tunnel/list");

    expect(res.code).toBe(401);
  });

  it("marks a non-envelope failure as a transport error", async () => {
    vi.spyOn(axios, "get").mockRejectedValueOnce(
      axiosError(502, "<html>bad gateway</html>"),
    );

    const res = await Network.get("/tunnel/list");

    expect(res.code).toBe(-1);
    expect(res.transportError).toBe(true);
  });
});
