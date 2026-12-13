"use client";

import dynamic from "next/dynamic";
import { useRouter } from "next/navigation";
import { useState } from "react";

const UnifiedArticleStudioOverlay = dynamic(
  () => import("./UnifiedArticleStudioOverlay"),
  { ssr: false },
);

export default function PostInlineEditTrigger({ postId }: { postId: number }) {
  const router = useRouter();
  const [editing, setEditing] = useState(false);

  return (
    <>
      <button
        type="button"
        className="xy-post-inline-edit-btn"
        onClick={() => setEditing(true)}
      >
        ✎ 编辑文章
      </button>
      {editing ? (
        <UnifiedArticleStudioOverlay
          postId={postId}
          onClose={() => setEditing(false)}
          onSaved={() => {
            router.refresh();
          }}
        />
      ) : null}
    </>
  );
}
