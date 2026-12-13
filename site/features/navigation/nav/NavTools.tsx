import type { ReactNode } from "react";
import MotionModeToggle from "../MotionModeToggle";
import ReadingModeToggle from "../ReadingModeToggle";
import ThemeToggle from "../ThemeToggle";

/** Reading / motion / theme stay one control set; each surface only places this group. */
export default function NavTools({ trailing }: { trailing?: ReactNode }) {
  return <div className="nav-tools">
    <ReadingModeToggle />
    <MotionModeToggle />
    <ThemeToggle />
    {trailing}
  </div>;
}
