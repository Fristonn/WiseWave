import frames from "../../../../../resources/images/lyrics-flipbook.svg?no-inline";

export function LyricsFlipbook() {
  return (
    <svg aria-hidden="true" className="size-full text-[#d8d5d0]" fill="none" viewBox="0 0 1200 1200" xmlns="http://www.w3.org/2000/svg">
      <g className="lyrics-flipbook-frames"><use href={`${frames}#frames`} /></g>
    </svg>
  );
}
