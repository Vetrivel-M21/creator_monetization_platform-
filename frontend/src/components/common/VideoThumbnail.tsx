import React, { useState } from 'react';
import { Film } from 'lucide-react';
import type { Video } from '../../types';
import { toAbsoluteMediaUrl } from '../../utils/thumbnail';

interface VideoThumbnailProps {
  video: Video;
  className?: string;
}

export const VideoThumbnail: React.FC<VideoThumbnailProps> = ({
  video,
  className = 'w-full h-full object-cover',
}) => {
  const [imgFailed, setImgFailed] = useState(false);
  const [videoFailed, setVideoFailed] = useState(false);

  const thumbSrc = toAbsoluteMediaUrl(video.thumbnailUrl || video.thumbnail_url);
  const rawMp4 = toAbsoluteMediaUrl(video.videoUrl || video.video_url);
  const isMp4 = rawMp4 !== '' && !rawMp4.includes('.m3u8');

  if (thumbSrc && !imgFailed) {
    return (
      <img
        src={thumbSrc}
        alt={video.title}
        className={className}
        loading="lazy"
        onError={() => setImgFailed(true)}
      />
    );
  }

  // Fallback to the video's first frame when no custom thumbnail exists
  if (isMp4 && !videoFailed) {
    const frameSrc = rawMp4.includes('#') ? rawMp4 : `${rawMp4}#t=0.5`;
    return (
      <video
        src={frameSrc}
        preload="metadata"
        muted
        playsInline
        className={`${className} pointer-events-none bg-slate-900`}
        onError={() => setVideoFailed(true)}
      />
    );
  }

  return (
    <div className="w-full h-full bg-slate-900 flex flex-col items-center justify-center text-slate-400">
      <Film size={24} className="opacity-50" />
    </div>
  );
};

