import { getDocument } from 'pdfjs-dist/legacy/build/pdf.mjs';

export class DocumentError extends Error {code:string;constructor(code:string,message:string){super(message);this.code=code}}
export async function extractDocument(filename:string,base64:string){
  if(!/\.(txt|md|pdf)$/i.test(filename))throw new DocumentError('UNSUPPORTED_FILE','支持 TXT、MD 和带文本层 PDF。');
  if(base64.length>Math.ceil(10*1024*1024/3)*4+4||!/^[A-Za-z0-9+/]*={0,2}$/.test(base64))throw new DocumentError('FILE_TOO_LARGE','文件需为有效内容，最多10 MiB。');
  const bytes=Buffer.from(base64,'base64');
  if(bytes.length>10*1024*1024)throw new DocumentError('FILE_TOO_LARGE','文件超过10 MiB，请拆分。');
  if(bytes.length===0)throw new DocumentError('EMPTY_FILE','文件没有内容。');
  const pages:Array<{page:number;start:number;end:number}>=[];
  let text='';
  if(/\.pdf$/i.test(filename)){
    if(bytes.subarray(0,5).toString()!=='%PDF-')throw new DocumentError('INVALID_PDF','文件不是有效PDF。');
    const task=getDocument({data:new Uint8Array(bytes),isEvalSupported:false,useSystemFonts:false,disableFontFace:true,stopAtErrors:true});
    try{
      const pdf=await task.promise;
      if(pdf.numPages>50)throw new DocumentError('PDF_PAGE_LIMIT','PDF最多50页，请拆分。');
      for(let number=1;number<=pdf.numPages;number++){
        const page=await pdf.getPage(number),content=await page.getTextContent();
        const body=content.items.map(item=>'str' in item?item.str+(item.hasEOL?'\n':' '):'').join('').trim();
        if(!body)throw new DocumentError('SCANNED_PDF_UNSUPPORTED',`第${number}页没有可提取的文本。当前不支持扫描PDF/OCR。`);
        const prefix=`【第${number}页】\n`,start=[...text].length;
        text+=prefix+body+'\n\n';pages.push({page:number,start,end:[...text].length});
        if([...text].length>50000)throw new DocumentError('TEXT_LIMIT','提取后超过50,000字符，请拆分。');
        page.cleanup();
      }
    }catch(error){if(error instanceof DocumentError)throw error;throw new DocumentError('PDF_PARSE_FAILED','PDF解析失败，可能已加密或格式损坏；没有保存空白结果。')}
    finally{await task.destroy()}
  }else{
    try{text=new TextDecoder('utf-8',{fatal:true}).decode(bytes)}catch{throw new DocumentError('INVALID_TEXT_ENCODING','文本需要UTF-8编码。')}
  }
  if(!text.trim())throw new DocumentError('EMPTY_TEXT','没有可提取的正文。');
  if([...text].length>50000)throw new DocumentError('TEXT_LIMIT','文本超过50,000字符，请拆分。');
  return {filename,text,pages,characterCount:[...text].length,bytes:bytes.length,status:'PENDING_CONFIRMATION'};
}
