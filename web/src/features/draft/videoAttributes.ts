import type { DraftVideo } from '../../api/types';

export function formatVideoSourceAttributes(
  video: Pick<DraftVideo, 'codec' | 'resolution' | 'hdrType' | 'dvProfile'>
): string {
  const codec = (video.codec || '').trim();
  const resolution = (video.resolution || '').trim();
  const hdr = (video.hdrType || '').trim();
  const dv = (video.dvProfile || '').trim();

  let hdrPart = hdr;
  if (hdr && dv) {
    if (!hdr.includes('(') && !hdr.toUpperCase().includes(dv.toUpperCase())) {
      hdrPart = `${hdr} (${dv})`;
    }
  } else if (!hdr && dv) {
    hdrPart = dv;
  }

  return [codec, resolution, hdrPart].filter(Boolean).join(' / ');
}
