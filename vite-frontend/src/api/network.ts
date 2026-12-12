import axios, { AxiosResponse } from "axios";

import {
  extractApiErrorMessage,
  isUnauthorizedError,
} from "@/api/error-message";
import { getPanelAddresses, isWebViewFunc } from "@/utils/panel";
import { clearSession, getToken } from "@/utils/session";

interface PanelAddress {
  name: string;
  address: string;
  inx: boolean;
}

const setPanelAddressesFunc = (newAddress: PanelAddress[]) => {
  newAddress.forEach((item) => {
    if (item.inx) {
      baseURL = `${item.address}/api/v1/`;
      axios.defaults.baseURL = baseURL;
    }
  });
};

function getWebViewPanelAddress() {
  (window as any).setAddresses = setPanelAddressesFunc;
  getPanelAddresses("setAddresses");
}

let baseURL: string = "";

export const reinitializeBaseURL = () => {
  if (isWebViewFunc()) {
    getWebViewPanelAddress();
  } else {
    baseURL = import.meta.env.VITE_API_BASE
      ? `${import.meta.env.VITE_API_BASE}/api/v1/`
      : "/api/v1/";
    axios.defaults.baseURL = baseURL;
  }
};

reinitializeBaseURL();

interface ApiResponse<T = unknown> {
  code: number;
  msg: string;
  data: T;
  transportError?: boolean;
}

interface RequestOptions {
  timeout?: number;
}

// 处理token失效的逻辑
function handleTokenExpired() {
  clearSession();

  // 跳转到登录页面
  if (window.location.pathname !== "/") {
    window.location.href = "/";
  }
}

// 检查响应是否为token失效：后端所有鉴权失败都返回 code 401，
// 不再依赖文案精确匹配（文案改动曾导致失效 token 不跳转登录页）。
function isTokenExpired(response: ApiResponse<unknown>) {
  return Boolean(response) && response.code === 401;
}

// 后端的鉴权失败（401/403）现在带真实 HTTP 状态码，axios 会把它们当作异常抛出；
// 响应体仍是标准 {code,msg} 信封，原样交给调用方按 code 处理（如 403 的权限提示）。
function extractApiEnvelope<T>(error: unknown): ApiResponse<T> | null {
  if (!axios.isAxiosError(error)) {
    return null;
  }
  const payload = error.response?.data as Partial<ApiResponse<T>> | undefined;

  if (!payload || typeof payload.code !== "number" || payload.code === 0) {
    return null;
  }

  return {
    code: payload.code,
    msg: typeof payload.msg === "string" ? payload.msg : "请求失败",
    data: (payload.data ?? null) as T,
  };
}

const Network = {
  get: function <T = unknown>(
    path: string = "",
    data: unknown = {},
    options: RequestOptions = {},
  ): Promise<ApiResponse<T>> {
    return new Promise(function (resolve) {
      // 如果baseURL是默认值且是WebView环境，说明没有设置面板地址
      if (baseURL === "") {
        resolve({
          code: -1,
          msg: " - 请先设置面板地址",
          data: null as T,
          transportError: true,
        });

        return;
      }

      axios
        .get(path, {
          params: data,
          timeout: options.timeout ?? 30000,
          headers: {
            Authorization: getToken(),
          },
        })
        .then(function (response: AxiosResponse<ApiResponse<T>>) {
          // 检查是否token失效
          if (isTokenExpired(response.data)) {
            handleTokenExpired();
          }

          resolve(response.data);
        })
        .catch(function (error: unknown) {
          const errorMessage = extractApiErrorMessage(error);

          // 检查是否是401错误（token失效）
          if (isUnauthorizedError(error)) {
            handleTokenExpired();

            resolve({
              code: 401,
              msg: "未登录或token已过期",
              data: null as T,
            });

            return;
          }

          const envelope = extractApiEnvelope<T>(error);

          if (envelope) {
            resolve(envelope);

            return;
          }

          resolve({
            code: -1,
            transportError: true,
            msg: errorMessage,
            data: null as T,
          });
        });
    });
  },

  post: function <T = unknown>(
    path: string = "",
    data: unknown = {},
    options: RequestOptions = {},
  ): Promise<ApiResponse<T>> {
    return new Promise(function (resolve) {
      // 如果baseURL是默认值且是WebView环境，说明没有设置面板地址
      if (baseURL === "") {
        resolve({
          code: -1,
          msg: " - 请先设置面板地址",
          data: null as T,
          transportError: true,
        });

        return;
      }

      axios
        .post(path, data, {
          timeout: options.timeout ?? 30000,
          headers: {
            Authorization: getToken(),
            "Content-Type": "application/json",
          },
        })
        .then(function (response: AxiosResponse<ApiResponse<T>>) {
          // 检查是否token失效
          if (isTokenExpired(response.data)) {
            handleTokenExpired();
          }

          resolve(response.data);
        })
        .catch(function (error: unknown) {
          const errorMessage = extractApiErrorMessage(error);

          // 检查是否是401错误（token失效）
          if (isUnauthorizedError(error)) {
            handleTokenExpired();

            resolve({
              code: 401,
              msg: "未登录或token已过期",
              data: null as T,
            });

            return;
          }

          const envelope = extractApiEnvelope<T>(error);

          if (envelope) {
            resolve(envelope);

            return;
          }

          resolve({
            code: -1,
            transportError: true,
            msg: errorMessage,
            data: null as T,
          });
        });
    });
  },
};

export default Network;
