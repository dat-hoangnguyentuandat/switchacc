import { CSSProperties } from 'react';
import antigravityIcon from '../assets/icons/antigravity.svg';

type RobotIconProps = {
  size?: number;
  className?: string;
  style?: CSSProperties;
};

export function RobotIcon({ className = 'nav-item-icon', size, style }: RobotIconProps) {
  return (
    <img
      src={antigravityIcon}
      className={className}
      width={size}
      height={size}
      style={style}
      alt=""
      aria-hidden="true"
    />
  );
}
