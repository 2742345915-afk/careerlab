import {getDocument,OPS} from 'pdfjs-dist/legacy/build/pdf.mjs';
import mammoth from 'mammoth';
import {extractLayout} from './document-layout.ts';
import {cleanText,DocumentError,suspectText,type DocumentBlock,type ParsePolicy} from './document-types.ts';
export {DocumentError} from './document-types.ts';

export async function extractDocument(filename:string,base64:string,policy:ParsePolicy='LOCAL_ONLY'){
 if(!/\.(txt|md|json|docx|pdf|png|jpe?g)$/i.test(filename))throw new DocumentError('UNSUPPORTED_FILE','支持 TXT、MD、JSON、DOCX、PDF 和 PNG/JPEG。');
 if(base64.length>Math.ceil(10*1024*1024/3)*4+4||!/^[A-Za-z0-9+/]*={0,2}$/.test(base64))throw new DocumentError('FILE_TOO_LARGE','文件需为有效内容，最多10 MiB。');
 const bytes=Buffer.from(base64,'base64');if(bytes.toString('base64')!==base64)throw new DocumentError('INVALID_FILE_ENCODING','需要标准base64文件内容。');
 if(bytes.length>10*1024*1024)throw new DocumentError('FILE_TOO_LARGE','文件超过10 MiB，请拆分。');if(!bytes.length)throw new DocumentError('EMPTY_FILE','文件没有内容。');
 let blocks:DocumentBlock[]=[];let scanned=false;
 if(/\.pdf$/i.test(filename)){
  if(bytes.subarray(0,5).toString()!=='%PDF-')throw new DocumentError('INVALID_PDF','文件不是有效PDF。');
  const task=getDocument({data:new Uint8Array(bytes),isEvalSupported:false,useSystemFonts:false,disableFontFace:true,stopAtErrors:true});
  try{const pdf=await task.promise;if(pdf.numPages>50)throw new DocumentError('PDF_PAGE_LIMIT','PDF最多50页，请拆分。');let count=0;
   for(let n=1;n<=pdf.numPages;n++){const page=await pdf.getPage(n),content=await page.getTextContent(),text=cleanText(content.items.map(item=>'str' in item?item.str+(item.hasEOL?'\n':' '):'').join(''));const suspect=suspectText(text)||text.replace(/\s/g,'').length<20;scanned||=suspect;blocks.push({page:n,type:'text',text,method:'PDFJS_TEXT',quality:suspect?'SUSPECT':'GOOD'});const ops=await page.getOperatorList();const imageOps=[OPS.paintImageXObject,OPS.paintInlineImageXObject,OPS.paintImageMaskXObject,OPS.paintXObject].filter((op):op is number=>typeof op==='number');const hasImage=ops.fnArray.some(op=>imageOps.includes(op));if(hasImage){const imageReview:DocumentBlock={page:n,type:'image',text:'',method:'PDFJS_IMAGE_DETECTED',quality:'MANUAL_REVIEW',reason:'EMBEDDED_IMAGE_REQUIRES_LAYOUT_REVIEW'};blocks.push(imageReview);scanned=true}count+=[...text].length;if(count>50000)throw new DocumentError('TEXT_LIMIT','提取后超过50,000字符，请拆分。');page.cleanup()}
  }catch(error){if(error instanceof DocumentError)throw error;throw new DocumentError('PDF_PARSE_FAILED','PDF解析失败，可能已加密或损坏。')}finally{await task.destroy()}
  if(policy==='KNOWLEDGE'){
   try{blocks=await extractLayout(filename,bytes,blocks)}catch{blocks=blocks.map(b=>({...b,quality:'MANUAL_REVIEW',reason:'LAYOUT_UNAVAILABLE_MANUAL_REVIEW'}))}
  }else if(scanned)throw new DocumentError('SCANNED_PDF_UNSUPPORTED','PDF含图片或缺少可靠文字层，请人工粘贴正文。');
 }else if(/\.(png|jpe?g)$/i.test(filename)){
  if(!((/\.png$/i.test(filename)&&bytes.subarray(0,8).equals(Buffer.from([137,80,78,71,13,10,26,10])))||(/\.jpe?g$/i.test(filename)&&bytes[0]===255&&bytes[1]===216)))throw new DocumentError('INVALID_IMAGE','图片文件头与类型不一致。');
  if(policy==='KNOWLEDGE'){try{blocks=await extractLayout(filename,bytes)}catch{blocks=[{page:1,type:'image',text:'',method:'IMAGE',quality:'MANUAL_REVIEW',reason:'LAYOUT_UNAVAILABLE_MANUAL_REVIEW'}]}}
  else blocks=[{page:1,type:'image',text:'',method:'IMAGE',quality:'MANUAL_REVIEW',reason:'LOCAL_IMAGE_REQUIRES_MANUAL_REVIEW'}];
 }else if(/\.docx$/i.test(filename)){
  if(bytes[0]!==80||bytes[1]!==75)throw new DocumentError('INVALID_DOCX','DOCX文件头无效。');
  try{const value=await mammoth.extractRawText({buffer:bytes});const fallback:DocumentBlock={page:1,type:'text',text:cleanText(value.value),method:'MAMMOTH',quality:value.messages.length?'MANUAL_REVIEW':'GOOD',...(value.messages.length?{reason:'DOCX_PARSE_WARNINGS'}:{})};blocks=policy==='KNOWLEDGE'?await extractLayout(filename,bytes,[fallback]):[fallback]}catch(error){if(error instanceof DocumentError)throw error;throw new DocumentError('DOCX_PARSE_FAILED','DOCX解析失败或文件损坏。')}
 }else{
  let text='';try{text=new TextDecoder('utf-8',{fatal:true}).decode(bytes)}catch{throw new DocumentError('INVALID_TEXT_ENCODING','文本需要UTF-8编码。')}
  if(/\.json$/i.test(filename)){try{JSON.parse(text)}catch{throw new DocumentError('INVALID_JSON_DOCUMENT','JSON文件语法无效。')}}
  blocks=[{page:1,type:'text',text:cleanText(text),method:'UTF8',quality:suspectText(text)?'MANUAL_REVIEW':'GOOD'}];
 }
 const pages:Array<{page:number;start:number;end:number;method:string}>=[];let text='';
 for(const page of [...new Set(blocks.map(b=>b.page))].sort((a,b)=>a-b)){
  const regions=blocks.filter(b=>b.page===page);const body=regions.map(b=>b.text).filter(Boolean).join('\n\n');if(!body)continue;
  const start=[...text].length;text+=(/\.pdf$/i.test(filename)?`【第${page}页】\n`:'')+body+'\n\n';pages.push({page,start,end:[...text].length,method:[...new Set(regions.map(b=>b.method))].join('+')});
 }
 if(pages.length){text=text.replace(/\n\n$/,'');pages[pages.length-1].end=[...text].length}
 if([...text].length>50000)throw new DocumentError('TEXT_LIMIT','文本超过50,000字符，请拆分。');
 const reviewQueue=blocks.filter(b=>b.quality!=='GOOD');if(!text.trim()&&!reviewQueue.length)throw new DocumentError('EMPTY_TEXT','没有可提取的正文。');
 return {filename,text,pages,blocks,reviewQueue,characterCount:[...text].length,bytes:bytes.length,status:reviewQueue.length?'NEEDS_MANUAL_REVIEW':'PENDING_CONFIRMATION',documentType:scanned?'SCANNED_OR_MIXED_PDF':/\.pdf$/i.test(filename)?'TEXT_PDF':'DOCUMENT'};
}
