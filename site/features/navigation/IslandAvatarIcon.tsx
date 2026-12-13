/** Minimal geometric SVG avatar tailored to the AXIS / 星屿 design language. */
export default function IslandAvatarIcon({
  size = 15,
  isAdmin = false,
}: {
  size?: number;
  isAdmin?: boolean;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      style={{ display: "block" }}
    >
      <circle
        cx="12"
        cy="8.5"
        r="3.6"
        stroke="currentColor"
        strokeWidth="1.85"
      />
      <path
        d="M5.2 19.2c1.15-3.25 3.65-4.95 6.8-4.95s5.65 1.7 6.8 4.95"
        stroke="currentColor"
        strokeWidth="1.85"
        strokeLinecap="round"
      />
      {isAdmin ? (
        <path
          d="M18.6 4.2l.65 1.45 1.45.65-1.45.65-.65 1.45-.65-1.45-1.45-.65 1.45-.65.65-1.45z"
          fill="currentColor"
        />
      ) : null}
    </svg>
  );
}
