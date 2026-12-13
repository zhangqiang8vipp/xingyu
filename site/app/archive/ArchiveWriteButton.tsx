"use client";

import dynamic from "next/dynamic";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";

const UnifiedArticleStudioOverlay = dynamic(
  () => import("@/features/reader/UnifiedArticleStudioOverlay"),
  { ssr: false },
);

export default function ArchiveWriteButton({
  isPersonalAccount,
  label = "+ 写文章",
  className = "archive-write-cta",
}: {
  isPersonalAccount: boolean;
  label?: string;
  className?: string;
}) {
  const router = useRouter();
  const searchParams = useSearchParams();
  const [open, setOpen] = useState(false);

  useEffect(() => {
    if (searchParams.get("write") === "1") {
      const frame = window.requestAnimationFrame(() => {
        setOpen(true);
        const next = new URL(window.location.href);
        next.searchParams.delete("write");
        window.history.replaceState(null, "", next.pathname + next.search);
      });
      return () => window.cancelAnimationFrame(frame);
    }
  }, [searchParams]);

  return (
    <>
      <button type="button" className={className} onClick={() => setOpen(true)}>
        <span>{label}</span>
      </button>
      {open ? (
        <UnifiedArticleStudioOverlay
          postId={null}
          isPersonalAccount={isPersonalAccount}
          onClose={() => setOpen(false)}
          onSaved={() => {
            router.refresh();
          }}
        />
      ) : null}
    </>
  );
}
