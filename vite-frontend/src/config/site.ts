import { getConfigByName, getConfigs, getPublicConfigByName } from "@/api";
import { isLoggedIn } from "@/utils/auth";

export type SiteConfig = typeof siteConfig;

// 缓存相关常量
const CACHE_PREFIX = "vite_config_";
const VERSION = import.meta.env.VITE_APP_VERSION || "dev";
// Shown in the WebView (mobile app) footer; follows the same build-time
// version instead of a hardcoded constant that drifted from the release tag.
const APP_VERSION = VERSION;
const DEFAULT_FAVICON = "/favicon.ico";
const DEFAULT_APP_NAME = "FLVX";

// 数据库初始值是上游的 "flux"，未设置站名时显示默认品牌
export const normalizeAppName = (value: string | null | undefined) => {
  const name = String(value ?? "").trim();

  return !name || name.toLowerCase() === "flux" ? DEFAULT_APP_NAME : name;
};
const FAVICON_LINK_ID = "app-favicon";
const PUBLIC_BRAND_CONFIG_KEYS = [
  "app_name",
  "app_logo",
  "app_favicon",
  "app_bg_image",
  "app_bg_image_light",
  "app_bg_image_dark",
  "is_commercial",
  "hide_footer_brand",
] as const;
const SENSITIVE_CONFIG_KEYS = new Set([
  "jwt_secret",
  "license_key",
  "license_machine_id",
  "machine_fingerprint",
  "cloudflare_secret_key",
]);
const GITHUB_REPO =
  import.meta.env.VITE_GITHUB_REPO ||
  "https://github.com/catlemoncat/FLVX-Plus";

const shouldPersistConfigKey = (key: string) => {
  return !SENSITIVE_CONFIG_KEYS.has(key.trim().toLowerCase());
};

const purgeSensitiveConfigCache = () => {
  SENSITIVE_CONFIG_KEYS.forEach((key) => {
    localStorage.removeItem(CACHE_PREFIX + key);
  });
};

const readCachedConfigs = (keys: readonly string[]) => {
  const cachedConfigs: Record<string, string> = {};
  let hasCachedData = false;

  keys.forEach((key) => {
    const cachedValue = configCache.get(key);

    if (cachedValue !== null) {
      cachedConfigs[key] = cachedValue;
      hasCachedData = true;
    }
  });

  return { cachedConfigs, hasCachedData };
};

const readAllCachedSafeConfigs = () => {
  const cachedConfigs: Record<string, string> = {};

  Object.keys(localStorage).forEach((storageKey) => {
    if (!storageKey.startsWith(CACHE_PREFIX)) {
      return;
    }

    const key = storageKey.slice(CACHE_PREFIX.length).trim().toLowerCase();

    if (!key || SENSITIVE_CONFIG_KEYS.has(key)) {
      return;
    }

    const value = localStorage.getItem(storageKey);

    if (value !== null) {
      cachedConfigs[key] = value;
    }
  });

  return cachedConfigs;
};

// Public brand lookups fan out to one request per key, and several components
// (favicon bootstrap, BrandLogo, the login page, the settings page) ask for
// them within the same tick. Share one in-flight request and keep the answer
// for a short while so a page load costs one round of requests, not three.
const PUBLIC_BRAND_CONFIG_TTL_MS = 15_000;
let publicBrandConfigsInFlight: Promise<Record<string, string>> | null = null;
let publicBrandConfigsFetchedAt = 0;
let publicBrandConfigsLast: Record<string, string> = {};
// Bumped by invalidation: a request that started before the bump must neither
// be handed to new callers nor commit its (pre-change) result to the cache.
let configCacheGeneration = 0;

export const invalidatePublicBrandConfigs = () => {
  configCacheGeneration += 1;
  publicBrandConfigsFetchedAt = 0;
  publicBrandConfigsLast = {};
  publicBrandConfigsInFlight = null;
  cachedConfigsInFlight = null;
};

const fetchPublicBrandConfigs = (): Promise<Record<string, string>> => {
  if (publicBrandConfigsInFlight) {
    return publicBrandConfigsInFlight;
  }

  if (
    publicBrandConfigsFetchedAt > 0 &&
    Date.now() - publicBrandConfigsFetchedAt < PUBLIC_BRAND_CONFIG_TTL_MS
  ) {
    return Promise.resolve({ ...publicBrandConfigsLast });
  }

  const generation = configCacheGeneration;
  const request = fetchPublicBrandConfigsUncached()
    .then((configs) => {
      if (
        generation === configCacheGeneration &&
        Object.keys(configs).length > 0
      ) {
        publicBrandConfigsLast = configs;
        publicBrandConfigsFetchedAt = Date.now();
      }

      return { ...configs };
    })
    .finally(() => {
      if (publicBrandConfigsInFlight === request) {
        publicBrandConfigsInFlight = null;
      }
    });

  publicBrandConfigsInFlight = request;

  return request;
};

const fetchPublicBrandConfigsUncached = async (): Promise<
  Record<string, string>
> => {
  const publicConfigMap: Record<string, string> = {};

  await Promise.all(
    PUBLIC_BRAND_CONFIG_KEYS.map(async (key) => {
      try {
        const response = await getPublicConfigByName(key);

        if (
          response.code === 0 &&
          response.data &&
          typeof response.data.value === "string"
        ) {
          const value = response.data.value;

          publicConfigMap[key] = value;
          configCache.set(key, value);
        }
      } catch {
        // ignore single key fetch error
      }
    }),
  );

  return publicConfigMap;
};

const getInitialConfig = () => {
  if (typeof window === "undefined") {
    return {
      name: "FLVX",
      version: VERSION,
      app_version: APP_VERSION,
      github_repo: GITHUB_REPO,
      app_logo: "",
      app_favicon: "",
      app_bg_image: "",
      app_bg_image_light: "",
      app_bg_image_dark: "",
      is_commercial: false,
      hide_footer_brand: false,
    };
  }

  purgeSensitiveConfigCache();

  const cachedAppName = localStorage.getItem(CACHE_PREFIX + "app_name");
  const cachedAppLogo = localStorage.getItem(CACHE_PREFIX + "app_logo") || "";
  const cachedAppFavicon =
    localStorage.getItem(CACHE_PREFIX + "app_favicon") || "";
  const cachedAppBgImage =
    localStorage.getItem(CACHE_PREFIX + "app_bg_image") || "";
  const cachedAppBgImageLight =
    localStorage.getItem(CACHE_PREFIX + "app_bg_image_light") || "";
  const cachedAppBgImageDark =
    localStorage.getItem(CACHE_PREFIX + "app_bg_image_dark") || "";
  const isCommercial =
    localStorage.getItem(CACHE_PREFIX + "is_commercial") === "true";
  const hideFooterBrand =
    localStorage.getItem(CACHE_PREFIX + "hide_footer_brand") === "true";

  if (cachedAppName) {
    return {
      name: normalizeAppName(cachedAppName),
      version: VERSION,
      app_version: APP_VERSION,
      github_repo: GITHUB_REPO,
      app_logo: cachedAppLogo,
      app_favicon: cachedAppFavicon,
      app_bg_image: cachedAppBgImage,
      app_bg_image_light: cachedAppBgImageLight,
      app_bg_image_dark: cachedAppBgImageDark,
      is_commercial: isCommercial,
      hide_footer_brand: isCommercial && hideFooterBrand,
    };
  }

  return {
    name: "FLVX",
    version: VERSION,
    app_version: APP_VERSION,
    github_repo: GITHUB_REPO,
    app_logo: cachedAppLogo,
    app_favicon: cachedAppFavicon,
    app_bg_image: cachedAppBgImage,
    app_bg_image_light: cachedAppBgImageLight,
    app_bg_image_dark: cachedAppBgImageDark,
    is_commercial: isCommercial,
    hide_footer_brand: isCommercial && hideFooterBrand,
  };
};

export const siteConfig = getInitialConfig();

// 缓存工具函数
export const configCache = {
  // 获取缓存的配置
  get: (key: string): string | null => {
    const cacheKey = CACHE_PREFIX + key;

    return localStorage.getItem(cacheKey);
  },

  // 设置缓存的配置
  set: (key: string, value: string): void => {
    const normalizedKey = key.trim().toLowerCase();

    if (!shouldPersistConfigKey(normalizedKey)) {
      configCache.remove(normalizedKey);

      return;
    }

    const cacheKey = CACHE_PREFIX + normalizedKey;

    localStorage.setItem(cacheKey, value);
  },

  // 删除指定配置的缓存
  remove: (key: string): void => {
    const cacheKey = CACHE_PREFIX + key;

    localStorage.removeItem(cacheKey);
  },

  // 清空所有配置缓存
  clear: (): void => {
    // 获取所有localStorage的key
    const keys = Object.keys(localStorage);

    keys.forEach((key) => {
      if (key.startsWith(CACHE_PREFIX)) {
        localStorage.removeItem(key);
      }
    });
  },
};

// 获取单个配置（优先从缓存）
export const getCachedConfig = async (key: string): Promise<string | null> => {
  const cachedValue = configCache.get(key);

  if (cachedValue !== null) {
    return cachedValue;
  }

  const response = await getConfigByName(key);

  if (
    response.code === 0 &&
    response.data &&
    typeof response.data.value === "string"
  ) {
    const value = response.data.value;

    if (shouldPersistConfigKey(key)) {
      configCache.set(key, value);
    }

    return value;
  }

  return null;
};

// 获取所有配置（优先从缓存）。同一时刻的并发调用共享一次请求。
let cachedConfigsInFlight: Promise<Record<string, string>> | null = null;

export const getCachedConfigs = (): Promise<Record<string, string>> => {
  if (cachedConfigsInFlight) {
    return cachedConfigsInFlight;
  }

  const request = getCachedConfigsUncached().finally(() => {
    if (cachedConfigsInFlight === request) {
      cachedConfigsInFlight = null;
    }
  });

  cachedConfigsInFlight = request;

  return request;
};

const getCachedConfigsUncached = async (): Promise<Record<string, string>> => {
  const {
    cachedConfigs: publicCachedConfigs,
    hasCachedData: hasPublicCachedData,
  } = readCachedConfigs(PUBLIC_BRAND_CONFIG_KEYS);

  if (!isLoggedIn()) {
    const publicConfigs = await fetchPublicBrandConfigs();

    if (Object.keys(publicConfigs).length > 0) {
      return { ...publicCachedConfigs, ...publicConfigs };
    }

    return publicCachedConfigs;
  }

  const cachedConfigs = readAllCachedSafeConfigs();
  const hasCachedData = Object.keys(cachedConfigs).length > 0;

  // 从API获取最新配置
  try {
    const response = await getConfigs();

    if (response.code === 0 && response.data) {
      const configs = response.data;

      // 仅将安全配置存入缓存，敏感项会从 localStorage 中移除
      Object.entries(configs).forEach(([key, value]) => {
        const normalizedKey = key.trim().toLowerCase();

        if (SENSITIVE_CONFIG_KEYS.has(normalizedKey)) {
          configCache.remove(normalizedKey);

          return;
        }

        if (shouldPersistConfigKey(normalizedKey)) {
          configCache.set(normalizedKey, value as string);
        }
      });

      return configs;
    }

    if (hasCachedData) {
      return cachedConfigs;
    }

    const publicConfigs = await fetchPublicBrandConfigs();

    return { ...publicCachedConfigs, ...publicConfigs };
  } catch {
    // API失败时返回缓存的数据
    if (hasCachedData) {
      return cachedConfigs;
    }

    const publicConfigs = await fetchPublicBrandConfigs();

    return hasPublicCachedData
      ? { ...publicCachedConfigs, ...publicConfigs }
      : publicConfigs;
  }
};

const updateDocumentFavicon = (faviconUrl: string) => {
  if (typeof document === "undefined") {
    return;
  }

  const normalized = faviconUrl.trim() || DEFAULT_FAVICON;

  let iconLink = document.head.querySelector<HTMLLinkElement>(
    `link#${FAVICON_LINK_ID}`,
  );

  if (!iconLink) {
    iconLink = document.createElement("link");
    iconLink.id = FAVICON_LINK_ID;
    iconLink.rel = "icon";
    document.head.appendChild(iconLink);
  }

  iconLink.rel = "icon";
  iconLink.href = normalized;
  if (normalized.startsWith("data:image/png")) {
    iconLink.type = "image/png";
  } else {
    iconLink.removeAttribute("type");
  }

  let shortcutIconLink = document.head.querySelector<HTMLLinkElement>(
    'link[rel="shortcut icon"]',
  );

  if (!shortcutIconLink) {
    shortcutIconLink = document.createElement("link");
    shortcutIconLink.rel = "shortcut icon";
    document.head.appendChild(shortcutIconLink);
  }

  shortcutIconLink.href = normalized;
  if (normalized.startsWith("data:image/png")) {
    shortcutIconLink.type = "image/png";
  } else {
    shortcutIconLink.removeAttribute("type");
  }

  const duplicatedIcons = Array.from(
    document.head.querySelectorAll<HTMLLinkElement>('link[rel="icon"]'),
  ).filter((link) => link !== iconLink);

  duplicatedIcons.forEach((link) => link.remove());
};

// 动态更新网站配置
export const updateSiteConfig = async (configMap?: Record<string, string>) => {
  const resolvedConfigMap = configMap ?? (await getCachedConfigs());

  Object.entries(resolvedConfigMap).forEach(([key, value]) => {
    const normalizedKey = key.trim().toLowerCase();

    if (SENSITIVE_CONFIG_KEYS.has(normalizedKey)) {
      configCache.remove(normalizedKey);

      return;
    }

    if (shouldPersistConfigKey(normalizedKey)) {
      configCache.set(normalizedKey, String(value));
    }
  });

  const hasAppName = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_name",
  );
  const hasAppLogo = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_logo",
  );
  const hasAppFavicon = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_favicon",
  );
  const hasAppBgImage = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_bg_image",
  );
  const hasAppBgImageLight = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_bg_image_light",
  );
  const hasAppBgImageDark = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_bg_image_dark",
  );

  const resolvedCommercial = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "is_commercial",
  )
    ? resolvedConfigMap.is_commercial === "true"
    : siteConfig.is_commercial;
  const appName = hasAppName
    ? String(resolvedConfigMap.app_name || "").trim()
    : siteConfig.name;
  const appLogo = hasAppLogo
    ? String(resolvedConfigMap.app_logo || "").trim()
    : (siteConfig.app_logo || "").trim();
  const appFavicon = hasAppFavicon
    ? String(resolvedConfigMap.app_favicon || "").trim()
    : (siteConfig.app_favicon || "").trim();
  const appBgImage = hasAppBgImage
    ? String(resolvedConfigMap.app_bg_image || "").trim()
    : (siteConfig.app_bg_image || "").trim();
  const appBgImageLight = hasAppBgImageLight
    ? String(resolvedConfigMap.app_bg_image_light || "").trim()
    : (siteConfig.app_bg_image_light || "").trim();
  const appBgImageDark = hasAppBgImageDark
    ? String(resolvedConfigMap.app_bg_image_dark || "").trim()
    : (siteConfig.app_bg_image_dark || "").trim();

  // 站名 / Logo / 图标是 FLVX Plus 自己的品牌设置，不依赖上游商业授权
  siteConfig.name = normalizeAppName(appName);
  siteConfig.app_logo = appLogo;
  siteConfig.app_favicon = appFavicon;
  siteConfig.app_bg_image = appBgImage;
  siteConfig.app_bg_image_light = appBgImageLight;
  siteConfig.app_bg_image_dark = appBgImageDark;
  if (
    Object.prototype.hasOwnProperty.call(resolvedConfigMap, "is_commercial")
  ) {
    siteConfig.is_commercial = resolvedCommercial;
  }
  if (
    Object.prototype.hasOwnProperty.call(resolvedConfigMap, "hide_footer_brand")
  ) {
    siteConfig.hide_footer_brand =
      resolvedCommercial && resolvedConfigMap.hide_footer_brand === "true";
  } else if (!resolvedCommercial) {
    siteConfig.hide_footer_brand = false;
  }

  if (typeof document !== "undefined") {
    document.title = siteConfig.name;
    window.dispatchEvent(new Event("site-config-updated"));
  }
  updateDocumentFavicon(siteConfig.app_favicon);
};

// 清除配置缓存的工具函数（用于需要强制重拉配置的场景）
export const clearConfigCache = (keys?: string[]) => {
  if (keys && keys.length > 0) {
    // 删除指定的配置缓存
    keys.forEach((key) => configCache.remove(key));
  } else {
    // 清空所有配置缓存
    configCache.clear();
  }
};

// 在页面加载时异步更新配置（如果有更新的话）
if (typeof window !== "undefined") {
  if (typeof document !== "undefined") {
    document.title = siteConfig.name;
  }
  updateDocumentFavicon(siteConfig.app_favicon);

  // 延迟执行，避免阻塞初始渲染
  setTimeout(() => {
    void updateSiteConfig();
  }, 50);
}
