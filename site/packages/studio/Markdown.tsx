import Markdown from "react-markdown";
import gfm from "remark-gfm";
import { memo } from "react";

// Never navigate the native webview to content supplied by another member.
export const Body = memo(function Body({ text }: { text: string }) {
  return (
    <div className="md9">
      <Markdown
        skipHtml
        remarkPlugins={[gfm]}
        components={{
          img: ({ alt }) => <span>{alt}</span>,
          a: ({ href, children }) =>
            href && /^https?:\/\//i.test(href) ? (
              <a href={href} target="_blank" rel="noopener noreferrer">
                {children}
              </a>
            ) : (
              <span>{children}</span>
            ),
        }}
      >
        {text}
      </Markdown>
    </div>
  );
});
