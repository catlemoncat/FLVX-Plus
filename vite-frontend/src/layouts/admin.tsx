import React, { useState, useEffect } from "react";
import { useNavigate, useLocation } from "react-router-dom";
import { toast } from "react-hot-toast";
import { AnimatePresence, motion } from "framer-motion";
import {
  Activity,
  ChevronRight,
  Waypoints,
  ArrowLeftRight,
  ChevronsLeft,
  ChevronsRight,
  Gauge,
  LayoutDashboard,
  Menu,
  Network,
  Server,
  Settings,
  Share2,
  UserRound,
  Users,
  UsersRound,
  X,
} from "lucide-react";

import { SharedWorkspaceBadge } from "@/components/plus-shared-workspace";
import { BrandLogo } from "@/components/brand-logo";
import { VersionFooter } from "@/components/version-footer";
import { getMonitorAccess } from "@/api";
import { siteConfig } from "@/config/site";
import { useSiteName } from "@/hooks/useSiteName";
import { useMobileBreakpoint } from "@/hooks/useMobileBreakpoint";
import { getAdminFlag } from "@/utils/session";
import { AppearanceMenu } from "@/components/appearance-menu";

type MenuSection = "工作台" | "高级网络" | "运营管理";

interface MenuItem {
  path: string;
  label: string;
  icon: React.ReactNode;
  section: MenuSection;
  adminOnly?: boolean;
}

const MENU_SECTIONS: MenuSection[] = ["工作台", "高级网络", "运营管理"];

export default function AdminLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const siteName = useSiteName();
  const navigate = useNavigate();
  const location = useLocation();
  const [mobileMenuVisible, setMobileMenuVisible] = useState(false);
  const [isCollapsed, setIsCollapsed] = useState(
    () => localStorage.getItem("sidebar_collapsed") === "true",
  );
  const [isAdmin, setIsAdmin] = useState(() => getAdminFlag());
  const [monitorAllowed, setMonitorAllowed] = useState<boolean | null>(null);
  const [monitorAccessReason, setMonitorAccessReason] = useState<string | null>(
    null,
  );
  const isMobile = useMobileBreakpoint();

  // 菜单项配置
  const iconClass = "h-[18px] w-[18px]";
  const menuItems: MenuItem[] = [
    {
      path: "/dashboard",
      label: "仪表盘",
      section: "工作台",
      icon: <LayoutDashboard className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/profile",
      label: "个人资料",
      section: "工作台",
      icon: <UserRound className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/forward",
      label: "转发管理",
      section: "工作台",
      icon: <ArrowLeftRight className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/tunnel",
      label: "隧道管理",
      section: "工作台",
      adminOnly: true,
      icon: <Network className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/node",
      label: "节点管理",
      section: "工作台",
      adminOnly: true,
      icon: <Server className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/user",
      label: "用户管理",
      section: "工作台",
      adminOnly: true,
      icon: <Users className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/limit",
      label: "限速管理",
      section: "工作台",
      adminOnly: true,
      icon: <Gauge className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/topology",
      label: "链路画布",
      section: "高级网络",
      icon: <Waypoints className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/group",
      label: "分组权限",
      section: "高级网络",
      adminOnly: true,
      icon: <UsersRound className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/panel-sharing",
      label: "面板共享",
      section: "高级网络",
      adminOnly: true,
      icon: <Share2 className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/monitor",
      label: "服务器监控",
      section: "运营管理",
      icon: <Activity className={iconClass} strokeWidth={1.9} />,
    },
    {
      path: "/config",
      label: "系统设置",
      section: "运营管理",
      adminOnly: true,
      icon: <Settings className={iconClass} strokeWidth={1.9} />,
    },
  ];

  useEffect(() => {
    // 获取用户信息
    const adminFlag = getAdminFlag();

    setIsAdmin(adminFlag);

    // Monitor permission is not strictly role-based; non-admin users may be
    // granted access explicitly. Fetch a lightweight capability flag so we can
    // avoid a confusing 403 navigation.
    if (adminFlag) {
      setMonitorAllowed(true);
      setMonitorAccessReason(null);

      return;
    }

    let cancelled = false;

    (async () => {
      try {
        const res = await getMonitorAccess();

        if (cancelled) return;
        if (res.code === 0 && res.data) {
          setMonitorAllowed(Boolean(res.data.allowed));
          setMonitorAccessReason(
            res.data.allowed ? null : res.data.reason || null,
          );

          return;
        }
        // Fail open to preserve legacy navigation behavior.
        setMonitorAllowed(true);
        setMonitorAccessReason(null);
      } catch {
        if (cancelled) return;
        setMonitorAllowed(true);
        setMonitorAccessReason(null);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (!isMobile) {
      setMobileMenuVisible(false);
    }
  }, [isMobile]);

  // 切换移动端菜单
  const toggleMobileMenu = () => {
    setMobileMenuVisible(!mobileMenuVisible);
  };

  // 隐藏移动端菜单
  const hideMobileMenu = () => {
    setMobileMenuVisible(false);
  };

  // 切换折叠状态
  const toggleCollapse = () => {
    const newCollapsed = !isCollapsed;

    setIsCollapsed(newCollapsed);
    localStorage.setItem("sidebar_collapsed", newCollapsed.toString());
  };

  // 菜单点击处理
  const handleMenuClick = (path: string) => {
    if (path === "/monitor" && monitorAllowed !== true) {
      if (monitorAllowed == null) {
        toast("正在检查监控权限，请稍后重试");

        return;
      }

      const hint =
        monitorAccessReason === "need_admin_grant"
          ? "暂无监控权限，请联系管理员在用户页面授予监控权限"
          : "暂无监控权限，请联系管理员授权";

      toast.error(hint);

      return;
    }

    navigate(path);
    if (isMobile) {
      hideMobileMenu();
    }
  };

  // 过滤菜单项（根据权限）
  const filteredMenuItems = menuItems.filter(
    (item) => !item.adminOnly || isAdmin,
  );

  const showLabels = isMobile || !isCollapsed;
  const currentItem = menuItems.find((m) => m.path === location.pathname);
  const extraTitles: Record<string, [string, string]> = {
    "/profile": ["工作台", "个人资料"],
    "/change-password": ["工作台", "修改密码"],
  };
  const [crumbSection, crumbTitle] = currentItem
    ? [currentItem.section, currentItem.label]
    : (extraTitles[location.pathname] ?? ["工作台", siteName]);
  const isFullBleed = location.pathname === "/topology";

  const themeButton = <AppearanceMenu />;

  return (
    <div
      className={`flvx-ops-shell flex ${isMobile ? "min-h-screen" : "h-screen"} bg-mesh-gradient overflow-hidden`}
    >
      {/* 移动端遮罩层 */}
      <AnimatePresence>
        {isMobile && mobileMenuVisible && (
          <motion.button
            animate={{ opacity: 1 }}
            aria-label="关闭菜单"
            className="fixed inset-0 z-40 bg-slate-950/50"
            exit={{ opacity: 0 }}
            initial={{ opacity: 0 }}
            transition={{ duration: 0.2 }}
            type="button"
            onClick={hideMobileMenu}
          />
        )}
      </AnimatePresence>

      {/* 左侧菜单栏（深色导航） */}
      <aside
        className={`
        flvx-ops-sidebar
        ${isMobile ? "fixed inset-y-0 left-0 shadow-2xl" : "relative h-full"}
        ${isMobile && !mobileMenuVisible ? "-translate-x-full" : "translate-x-0"}
        ${isMobile ? "w-72" : isCollapsed ? "w-[76px]" : "w-[236px]"}
        bg-sidebar text-[var(--sidebar-fg)]
        z-50 transition-[width,transform] duration-300 ease-in-out
        flex flex-col flex-shrink-0`}
      >
        {/* Logo 区域 */}
        <div
          className={`flex flex-shrink-0 items-center gap-3 overflow-hidden whitespace-nowrap pt-6 pb-4 ${showLabels ? "px-6" : "justify-center px-0"}`}
        >
          <div className="flex h-[38px] w-[38px] flex-shrink-0 items-center justify-center rounded-[11px] bg-[var(--sidebar-brand)] text-white">
            <BrandLogo size={22} />
          </div>
          {showLabels && (
            <div className="min-w-0 flex-1">
              <h1 className="truncate text-[19px] font-bold leading-tight tracking-[-0.5px] text-[var(--sidebar-title)]">
                {siteName}
              </h1>
              <div className="text-[10px] font-medium tracking-[1.5px] text-[var(--sidebar-muted)]">
                NETWORK CONTROL
              </div>
              <SharedWorkspaceBadge />
            </div>
          )}
          {isMobile && (
            <button
              aria-label="关闭菜单"
              className="ml-auto flex h-8 w-8 items-center justify-center rounded-lg text-[var(--sidebar-muted)] hover:bg-[var(--sidebar-hover-bg)] hover:text-[var(--sidebar-title)]"
              type="button"
              onClick={hideMobileMenu}
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </div>

        {/* 菜单导航 */}
        <nav className="flex-1 overflow-y-auto overflow-x-hidden px-4 pb-4 scrollbar-hide">
          {MENU_SECTIONS.map((section) => {
            const items = filteredMenuItems.filter(
              (m) => m.section === section,
            );

            if (!items.length) return null;

            return (
              <div key={section}>
                {showLabels ? (
                  <div className="mx-3 mb-[7px] mt-[22px] text-[11px] text-[var(--sidebar-label)]">
                    {section}
                  </div>
                ) : (
                  <div className="mx-auto my-3 h-px w-8 bg-[var(--sidebar-border)]" />
                )}
                <ul className="space-y-0.5">
                  {items.map((item) => {
                    const isActive = location.pathname === item.path;
                    const isMonitorBlocked =
                      item.path === "/monitor" && monitorAllowed !== true;

                    return (
                      <li key={item.path}>
                        <button
                          aria-current={isActive ? "page" : undefined}
                          aria-disabled={isMonitorBlocked}
                          className={`relative flex h-[42px] w-full items-center rounded-lg text-left text-sm transition-colors duration-150
                            ${showLabels ? "gap-3 px-3" : "justify-center px-0"}
                            ${isMonitorBlocked ? "opacity-50" : ""}
                            ${isActive ? "bg-[var(--sidebar-active-bg)] font-medium text-[var(--sidebar-active-fg)]" : "text-[var(--sidebar-item)] hover:bg-[var(--sidebar-hover-bg)] hover:text-[var(--sidebar-title)]"}`}
                          title={!showLabels ? item.label : undefined}
                          type="button"
                          onClick={() => handleMenuClick(item.path)}
                        >
                          <span className="flex h-5 w-5 flex-shrink-0 items-center justify-center">
                            {item.icon}
                          </span>
                          {showLabels && (
                            <span className="truncate">{item.label}</span>
                          )}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </div>
            );
          })}
        </nav>

        {/* 底部：版本与折叠 */}
        <div
          className={`flex flex-shrink-0 items-center border-t border-[var(--sidebar-border)] px-4 py-3 ${showLabels ? "justify-between" : "justify-center"}`}
        >
          {showLabels && (
            <VersionFooter
              updateBadgeClassName="ml-2 inline-flex items-center rounded-full bg-danger px-2 py-0.5 text-[10px] font-semibold tracking-wide text-white"
              version={siteConfig.version}
              versionClassName="px-2 text-[11px] text-[var(--sidebar-label)]"
            />
          )}
          {!isMobile && (
            <button
              aria-label={isCollapsed ? "展开侧边栏" : "收起侧边栏"}
              className="flex h-8 w-8 items-center justify-center rounded-lg text-[var(--sidebar-label)] transition-colors hover:bg-[var(--sidebar-hover-bg)] hover:text-[var(--sidebar-title)]"
              title={isCollapsed ? "展开" : "收起"}
              type="button"
              onClick={toggleCollapse}
            >
              {isCollapsed ? (
                <ChevronsRight className="h-4 w-4" />
              ) : (
                <ChevronsLeft className="h-4 w-4" />
              )}
            </button>
          )}
        </div>
      </aside>

      {/* 主内容区域 */}
      <div
        className={`relative flex min-w-0 flex-1 flex-col ${isMobile ? "min-h-0" : "h-full overflow-hidden"}`}
      >
        {/* 顶栏：面包屑 + 工具 */}
        <header className="sticky top-0 z-30 flex h-[60px] flex-shrink-0 items-center justify-between gap-3 border-b border-border bg-content1 px-4 lg:h-[68px] lg:px-8">
          <div className="flex min-w-0 items-center gap-3">
            {isMobile && (
              <button
                aria-label="打开菜单"
                className="flex h-9 w-9 items-center justify-center rounded-lg border border-border text-default-700"
                type="button"
                onClick={toggleMobileMenu}
              >
                <Menu className="h-[18px] w-[18px]" />
              </button>
            )}
            <nav
              aria-label="面包屑"
              className="flex min-w-0 items-center gap-1.5 text-[13px] text-default-500"
            >
              <span className="hidden sm:inline">{crumbSection}</span>
              <ChevronRight className="hidden h-3.5 w-3.5 sm:inline" />
              <b className="truncate font-semibold text-foreground">
                {crumbTitle}
              </b>
            </nav>
          </div>
          <div className="flex items-center gap-3">{themeButton}</div>
        </header>

        {/* 主内容 */}
        <main
          className={`flex-1 ${isFullBleed ? "overflow-hidden" : "overflow-y-auto"}`}
        >
          <AnimatePresence mode="wait">
            <motion.div
              key={location.pathname}
              animate={{ opacity: 1, y: 0 }}
              className={
                isFullBleed
                  ? "h-full w-full"
                  : "mx-auto h-full w-full max-w-[1560px] lg:px-4 lg:py-3"
              }
              exit={{ opacity: 0, y: -4 }}
              initial={{ opacity: 0, y: 6 }}
              transition={{ duration: 0.18, ease: [0.25, 0.46, 0.45, 0.94] }}
            >
              {children}
            </motion.div>
          </AnimatePresence>
        </main>
      </div>
    </div>
  );
}
