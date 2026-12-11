import type { ReactNode } from "react";

import { Card, CardBody } from "@/shadcn-bridge/heroui/card";

interface MetricCardProps {
  title: string;
  value: string | number;
  iconClassName: string;
  icon: ReactNode;
  bottomContent?: ReactNode;
}

export const MetricCard = ({
  title,
  value,
  iconClassName,
  icon,
  bottomContent,
}: MetricCardProps) => {
  return (
    <Card className="flvx-metric min-h-44 flex flex-col justify-between overflow-hidden">
      <CardBody className="!p-4 md:!p-5 h-full flex flex-col justify-between overflow-visible">
        <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <p className="text-[13px] font-medium text-default-500 truncate">
              {title}
            </p>
            <div className={`p-2 rounded-lg flex-shrink-0 ${iconClassName}`}>
              {icon}
            </div>
          </div>
          <p
            className="flvx-metric-value text-[22px] xl:text-[26px] leading-tight font-semibold tracking-tight tabular-nums text-foreground break-words line-clamp-2"
            title={String(value)}
          >
            {value}
          </p>
        </div>
        <div className="mt-auto pt-4">{bottomContent}</div>
      </CardBody>
    </Card>
  );
};
