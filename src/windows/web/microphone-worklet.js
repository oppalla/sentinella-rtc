// Only loaded after the user activates the microphone. Average downsampling,
// G.711 A-law / 8 kHz mono, 320 samples per packet (40 ms), no audio files.
export function linearToAlaw(sample){
 let pcm=Math.max(-32768,Math.min(32767,Math.round(sample*32768))),mask=0xd5;
 if(pcm<0){mask=0x55;pcm=-pcm-1;}
 pcm=Math.min(pcm,32767);
 let segment=0;for(let end=255;pcm>end&&segment<7;end=(end<<1)|1)segment++;
 return ((segment<<4)|((pcm>>(segment?segment+3:4))&15))^mask;
}
export class VoiceEncoder{
 constructor(rate,emit){this.ratio=rate/8000;this.emit=emit;this.weight=0;this.sum=0;this.frame=new Uint8Array(320);this.offset=0;}
 push(samples){for(const sample of samples){let left=1;while(left>1e-9){const part=Math.min(left,this.ratio-this.weight);this.sum+=sample*part;this.weight+=part;left-=part;if(this.weight>=this.ratio-1e-9){this.frame[this.offset++]=linearToAlaw(this.sum/this.ratio);this.weight=0;this.sum=0;if(this.offset===320){this.emit(this.frame);this.frame=new Uint8Array(320);this.offset=0;}}}}}
}
if(typeof AudioWorkletProcessor!=='undefined'){
 class MicrophoneProcessor extends AudioWorkletProcessor{
  constructor(){super();this.encoder=new VoiceEncoder(sampleRate,b=>this.port.postMessage(b,[b.buffer]));}
  process(inputs,outputs){for(const output of outputs)for(const c of output)c.fill(0);const input=inputs[0]?.[0];if(input)this.encoder.push(input);return true;}
 }
 registerProcessor('viewer-microphone',MicrophoneProcessor);
}
