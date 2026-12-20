import { useState, useEffect, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "./bridge";
import { Globe } from "lucide-react";

// Limit concurrent icon reads so scrolling cannot starve navigation or job updates.
const queue: Array<() => void> = [];
let active = 0;
async function fetchIcon(epoch: string, path: string, signal: AbortSignal) {
  if (active >= 3) await new Promise<void>((resolve) => queue.push(resolve));
  active++;
  try {
    if (signal.aborted) return "";
    const v = await api.Workbench(epoch, path, "", false, []);
    return v.icon || "";
  } finally {
    active--;
    queue.shift()?.();
  }
}
export function Avatar({
  epoch,
  path,
  name,
}: {
  epoch?: string;
  path?: string;
  name: string;
}) {
  const holder = useRef<HTMLSpanElement>(null);
  const [visible, seen] = useState(false),
    [broken, fail] = useState(false);
  useEffect(() => {
    fail(false);
    const observer = new IntersectionObserver(([entry]) =>
      seen(entry.isIntersecting),
    );
    if (holder.current) observer.observe(holder.current);
    return () => observer.disconnect();
  }, [path, epoch]);
  const icon = useQuery({
    queryKey: ["avatar", epoch, path],
    enabled:
      visible &&
      !!epoch &&
      !!path &&
      /^\/icon\/(site|repo)\/[0-9]+$/.test(path),
    queryFn: ({ signal }) => fetchIcon(epoch!, path!, signal),
    staleTime: 600000,
    gcTime: 180000,
    retry: false,
  });
  const domain = name.replace(/^https?:\/\/(www\.)?/i, "").split("/")[0];
  const hue = Array.from(domain).reduce(
    (v, c) => (v * 31 + c.charCodeAt(0)) % 360,
    0,
  );
  return (
    <span
      ref={holder}
      className="siteAvatar"
      role="img"
      aria-label={domain || "LinkRadar"}
      style={{ backgroundColor: "hsl(" + hue + " 48% 33%)" }}
    >
      {!broken &&
      icon.data &&
      /^data:image\/(png|jpeg|gif|webp|x-icon|vnd\.microsoft\.icon);base64,/.test(
        icon.data,
      ) ? (
        <img src={icon.data} alt="" onError={() => fail(true)} />
      ) : (
        domain[0]?.toUpperCase() || <Globe />
      )}
    </span>
  );
}
