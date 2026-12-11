import {
  Route,
  Routes,
  useLocation,
  useNavigate,
  Navigate,
} from "react-router-dom";
import { Suspense, lazy, useEffect } from "react";
import { AnimatePresence } from "framer-motion";

import AdminLayout from "@/layouts/admin";
import H5Layout from "@/layouts/h5";
import H5SimpleLayout from "@/layouts/h5-simple";
import { PageLoadingState } from "@/components/page-state";
import { isAdmin, isLoggedIn } from "@/utils/auth";
import { siteConfig, updateSiteConfig } from "@/config/site";
import { useH5Mode } from "@/hooks/useH5Mode";
import {
  SESSION_UPDATED_EVENT,
  getPasswordChangeRequired,
  SESSION_STORAGE_KEYS,
} from "@/utils/session";
import { useThemeContext } from "@/themes/context";

// Pages are split into their own chunks so the login screen does not pay for
// the whole admin bundle; layouts stay eager because every protected route
// needs one of them anyway.
const IndexPage = lazy(() => import("@/pages/index"));
const ChangePasswordPage = lazy(() => import("@/pages/change-password"));
const DashboardPage = lazy(() => import("@/pages/dashboard"));
const MonitorPage = lazy(() => import("@/pages/monitor"));
const ForwardPage = lazy(() => import("@/pages/forward"));
const TunnelPage = lazy(() => import("@/pages/tunnel"));
const NodePage = lazy(() => import("@/pages/node"));
const UserPage = lazy(() => import("@/pages/user"));
const GroupPage = lazy(() => import("@/pages/group"));
const ProfilePage = lazy(() => import("@/pages/profile"));
const LimitPage = lazy(() => import("@/pages/limit"));
const ConfigPage = lazy(() => import("@/pages/config"));
const PanelSharingPage = lazy(() => import("@/pages/panel-sharing"));
const TopologyPage = lazy(() => import("@/pages/topology"));

const RouteFallback = () => (
  <PageLoadingState className="min-h-[50vh]" message="页面加载中..." />
);

const ProtectedRoute = ({
  children,
  useSimpleLayout = false,
  skipLayout = false,
  requireAdmin = false,
}: {
  children: React.ReactNode;
  useSimpleLayout?: boolean;
  skipLayout?: boolean;
  /** Admin-only page: non-admin sessions are sent back to the dashboard. */
  requireAdmin?: boolean;
}) => {
  const isH5 = useH5Mode();
  const location = useLocation();
  const authenticated = isLoggedIn();

  if (!authenticated) {
    return <Navigate replace to="/" />;
  }

  if (getPasswordChangeRequired() && location.pathname !== "/change-password") {
    return <Navigate replace to="/change-password" />;
  }

  // Role comes from the signed JWT claim (role_id 0 = admin), the same check
  // the admin pages themselves use. The backend enforces this independently;
  // the redirect only keeps non-admins off pages that would show them errors.
  if (requireAdmin && !isAdmin()) {
    return <Navigate replace to="/dashboard" />;
  }

  // 如果跳过布局，直接返回子组件
  if (skipLayout) {
    return <>{children}</>;
  }

  // 根据模式和页面类型选择布局
  const Layout =
    isH5 && useSimpleLayout ? H5SimpleLayout : isH5 ? H5Layout : AdminLayout;

  return <Layout>{children}</Layout>;
};

// 登录页面路由组件 - 已登录则重定向到dashboard
const LoginRoute = () => {
  const authenticated = isLoggedIn();
  const navigate = useNavigate();

  useEffect(() => {
    if (authenticated) {
      // 使用 React Router 导航，避免无限跳转
      navigate(
        getPasswordChangeRequired() ? "/change-password" : "/dashboard",
        { replace: true },
      );
    }
  }, [authenticated, navigate]);

  if (authenticated) {
    return (
      <Navigate
        replace
        to={getPasswordChangeRequired() ? "/change-password" : "/dashboard"}
      />
    );
  }

  return <IndexPage />;
};

function App() {
  const location = useLocation();
  const navigate = useNavigate();
  const { effectiveMode } = useThemeContext();

  // 全局登录状态监听，当检测到未登录且不在首页时，跳转到首页
  useEffect(() => {
    const handleSessionUpdate = () => {
      if (!isLoggedIn() && location.pathname !== "/") {
        // A client-side navigate() here leaves the page blank: the route
        // transition below runs in AnimatePresence mode="wait", and the exiting
        // protected route re-renders as <Navigate> once the session is gone, so
        // its exit animation never completes and the login page never mounts.
        // A full reload to "/" also drops any in-memory state of the old session.
        window.location.replace("/");
      }
    };

    const handleStorage = (event: StorageEvent) => {
      if (event.key === null || event.key === SESSION_STORAGE_KEYS.token)
        handleSessionUpdate();
    };

    window.addEventListener("storage", handleStorage);
    window.addEventListener(SESSION_UPDATED_EVENT, handleSessionUpdate);

    return () => {
      window.removeEventListener("storage", handleStorage);
      window.removeEventListener(SESSION_UPDATED_EVENT, handleSessionUpdate);
    };
  }, [location.pathname, navigate]);

  // 处理自定义背景图片
  useEffect(() => {
    const updateBg = () => {
      const customBg =
        (effectiveMode === "dark"
          ? siteConfig.app_bg_image_dark
          : siteConfig.app_bg_image_light) || siteConfig.app_bg_image;

      if (customBg) {
        if (customBg === "theme") {
          document.documentElement.style.removeProperty("--custom-bg-image");
          document.documentElement.style.removeProperty("--custom-bg-color");
          document.documentElement.classList.add("has-theme-bg");
          document.documentElement.classList.remove("has-custom-bg");
        } else if (
          customBg.startsWith("http") ||
          customBg.startsWith("data:") ||
          customBg.startsWith("/") ||
          customBg.startsWith("blob:")
        ) {
          // Quote the URL and strip characters that could terminate the
          // string, so an admin-entered value cannot inject further CSS.
          document.documentElement.style.setProperty(
            "--custom-bg-image",
            `url("${customBg.replace(/["\\\n\r]/g, "")}")`,
          );
          document.documentElement.style.setProperty(
            "--custom-bg-color",
            "transparent",
          );
          document.documentElement.classList.add("has-custom-bg");
          document.documentElement.classList.remove("has-theme-bg");
        } else {
          // Assume solid color like "#ffffff", "white", etc.
          document.documentElement.style.setProperty(
            "--custom-bg-image",
            "none",
          );
          document.documentElement.style.setProperty(
            "--custom-bg-color",
            customBg,
          );
          document.documentElement.classList.add("has-custom-bg");
          document.documentElement.classList.remove("has-theme-bg");
        }
      } else {
        document.documentElement.style.removeProperty("--custom-bg-image");
        document.documentElement.style.removeProperty("--custom-bg-color");
        document.documentElement.classList.remove("has-custom-bg");
        document.documentElement.classList.remove("has-theme-bg");
      }
    };

    updateBg();
    window.addEventListener("site-config-updated", updateBg);

    return () => {
      window.removeEventListener("site-config-updated", updateBg);
    };
  }, [effectiveMode]);

  // 立即设置页面标题（使用已从缓存读取的配置）
  useEffect(() => {
    document.title = siteConfig.name;

    void updateSiteConfig();

    const handleConfigUpdate = () => {
      void updateSiteConfig();
    };

    window.addEventListener("configUpdated", handleConfigUpdate);

    return () => {
      window.removeEventListener("configUpdated", handleConfigUpdate);
    };
  }, []);

  return (
    <AnimatePresence mode="wait">
      {/* Keyed on the path so AnimatePresence still sees one child per route. */}
      <Suspense key={location.pathname} fallback={<RouteFallback />}>
        <Routes location={location}>
          <Route element={<LoginRoute />} path="/" />
          <Route
            element={
              <ProtectedRoute skipLayout={true}>
                <ChangePasswordPage />
              </ProtectedRoute>
            }
            path="/change-password"
          />
          <Route
            element={
              <ProtectedRoute>
                <DashboardPage />
              </ProtectedRoute>
            }
            path="/dashboard"
          />
          <Route
            element={
              <ProtectedRoute>
                <MonitorPage />
              </ProtectedRoute>
            }
            path="/monitor"
          />
          <Route
            element={
              <ProtectedRoute>
                <ForwardPage />
              </ProtectedRoute>
            }
            path="/forward"
          />
          <Route
            element={
              <ProtectedRoute>
                <TunnelPage />
              </ProtectedRoute>
            }
            path="/tunnel"
          />
          <Route
            element={
              <ProtectedRoute>
                <TopologyPage />
              </ProtectedRoute>
            }
            path="/topology"
          />
          <Route
            element={
              <ProtectedRoute>
                <NodePage />
              </ProtectedRoute>
            }
            path="/node"
          />
          <Route
            element={
              <ProtectedRoute requireAdmin useSimpleLayout={true}>
                <UserPage />
              </ProtectedRoute>
            }
            path="/user"
          />
          <Route
            element={
              <ProtectedRoute requireAdmin useSimpleLayout={true}>
                <GroupPage />
              </ProtectedRoute>
            }
            path="/group"
          />
          <Route
            element={
              <ProtectedRoute>
                <ProfilePage />
              </ProtectedRoute>
            }
            path="/profile"
          />
          <Route
            element={
              <ProtectedRoute requireAdmin useSimpleLayout={true}>
                <LimitPage />
              </ProtectedRoute>
            }
            path="/limit"
          />
          <Route
            element={
              <ProtectedRoute requireAdmin>
                <ConfigPage />
              </ProtectedRoute>
            }
            path="/config"
          />
          <Route
            element={
              <ProtectedRoute requireAdmin useSimpleLayout={true}>
                <PanelSharingPage />
              </ProtectedRoute>
            }
            path="/panel-sharing"
          />
        </Routes>
      </Suspense>
    </AnimatePresence>
  );
}

export default App;
