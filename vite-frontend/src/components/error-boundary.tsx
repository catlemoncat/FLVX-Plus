import { Component, type ErrorInfo, type ReactNode } from "react";

interface ErrorBoundaryProps {
  children: ReactNode;
}

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

/**
 * Last-resort boundary around the whole app. Without it a render-time
 * exception unmounts the React tree and leaves a blank page with no way back
 * short of knowing to refresh.
 */
export class ErrorBoundary extends Component<
  ErrorBoundaryProps,
  ErrorBoundaryState
> {
  state: ErrorBoundaryState = { hasError: false, message: "" };

  static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
    return {
      hasError: true,
      message: error instanceof Error ? error.message : String(error ?? ""),
    };
  }

  componentDidCatch(error: unknown, info: ErrorInfo): void {
    // eslint-disable-next-line no-console
    console.error("Unhandled render error:", error, info.componentStack);
  }

  private handleReload = () => {
    window.location.reload();
  };

  render() {
    if (!this.state.hasError) {
      return this.props.children;
    }

    return (
      <div
        className="flex min-h-screen flex-col items-center justify-center gap-4 bg-background p-6 text-center text-foreground"
        role="alert"
      >
        <h1 className="text-lg font-semibold">页面出错了</h1>
        <p className="max-w-md text-sm text-default-500">
          界面渲染时发生异常，请重新加载页面。若问题持续出现，请联系管理员。
        </p>
        {this.state.message && (
          <pre className="max-w-full overflow-x-auto rounded-md bg-default-100 px-3 py-2 text-left text-xs text-default-600">
            {this.state.message}
          </pre>
        )}
        <button
          className="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground transition-colors hover:bg-primary/90"
          type="button"
          onClick={this.handleReload}
        >
          重新加载
        </button>
      </div>
    );
  }
}
