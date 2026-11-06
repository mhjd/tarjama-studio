package studio

// A source is limited to two hours. The timeline permits each piece to take
// up to four times its source duration (minimum playback speed 0.25x).
// The separate output bound therefore covers every accepted timeline.
const maxDubbingSourceMS int64 = 2 * 60 * 60 * 1000
const maxDubbingOutputMS int64 = 4 * maxDubbingSourceMS
const maxDubbingOutputSamples int64 = maxDubbingOutputMS * 48 // mono, 48 kHz
