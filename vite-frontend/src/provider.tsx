import * as React from "react";
import { useHref, useNavigate } from "react-router-dom";
import { Toaster } from "react-hot-toast";
import { I18nProvider } from "@react-aria/i18n";

import { HeroUIProvider } from "@/shadcn-bridge/heroui/system";
import { ThemeProvider } from "@/components/theme-provider";

export interface ProvidersProps {
  children: React.ReactNode;
}

export function Provider({ children }: ProvidersProps) {
  const navigate = useNavigate();

  return (
    <I18nProvider locale="zh-CN">
      <HeroUIProvider navigate={navigate} useHref={useHref}>
        <ThemeProvider>
          {children}
          <Toaster
            position="top-center"
            toastOptions={{
              duration: 2000,
              style: {
                background: "var(--toaster-bg, var(--content1))",
                color: "var(--toaster-color, var(--foreground))",
                border: "1px solid var(--toaster-border, var(--border))",
              },
              success: {
                duration: 2000,
                style: {
                  background: "var(--success)",
                  color: "var(--success-foreground)",
                },
              },
              error: {
                duration: 2000,
                style: {
                  background: "var(--danger)",
                  color: "var(--danger-foreground)",
                },
              },
            }}
          />
        </ThemeProvider>
      </HeroUIProvider>
    </I18nProvider>
  );
}
