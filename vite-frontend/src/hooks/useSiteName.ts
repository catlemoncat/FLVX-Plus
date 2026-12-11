import { useEffect, useState } from "react";

import { siteConfig } from "@/config/site";

/** 当前站点名称；在「品牌设置」保存后无需刷新即可更新 */
export function useSiteName(): string {
  const [name, setName] = useState(siteConfig.name);

  useEffect(() => {
    const sync = () => setName(siteConfig.name);

    sync();
    window.addEventListener("site-config-updated", sync);

    return () => window.removeEventListener("site-config-updated", sync);
  }, []);

  return name;
}
