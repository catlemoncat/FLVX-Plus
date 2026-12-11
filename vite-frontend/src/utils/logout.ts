import { invalidatePublicBrandConfigs } from "@/config/site";
import { clearSession } from "@/utils/session";

/**
 * 安全退出登录函数
 * 清除登录相关数据，并丢弃短期缓存的公开品牌配置（登录页重新拉取）。
 */
export const safeLogout = () => {
  clearSession();
  invalidatePublicBrandConfigs();
};
