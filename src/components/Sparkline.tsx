import React from "react";

interface SparklineProps {
  data: number[];
  max?: number;
  height?: number;
  color?: string;
}

export const Sparkline: React.FC<SparklineProps> = ({
  data,
  max = 100,
  height = 24,
  color = "var(--ink-bar)",
}) => {
  const safe = data.length > 1 ? data : [0, ...data];
  const width = 180;
  const ceiling = Math.max(max, ...safe, 1);
  const pts = safe
    .map((v, i) => {
      const x = (i / Math.max(1, safe.length - 1)) * width;
      const y = height - 2 - (Math.max(0, v) / ceiling) * (height - 4);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");

  return (
    <svg
      width="100%"
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      <polyline
        fill="none"
        stroke={color}
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        points={pts}
      />
    </svg>
  );
};
