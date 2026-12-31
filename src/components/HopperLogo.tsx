import React from "react";
import hopperIcon from "../assets/hopper-icon.png";

export const HopperLogo: React.FC<{ size?: number }> = ({ size = 22 }) => (
  <img
    src={hopperIcon}
    width={size}
    height={size}
    alt="Hopper"
    style={{
      width: size,
      height: size,
      borderRadius: Math.max(4, Math.round(size * 0.24)),
      display: "block",
      flexShrink: 0,
      border: "1px solid var(--border-subtle)",
    }}
  />
);
