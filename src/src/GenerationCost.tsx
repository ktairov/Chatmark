import { useI18n } from "./i18n";

export function GenerationCost({cost,label="Response cost (USD)"}:{cost?:number|null;label?:string}) {
  const {t,locale}=useI18n();
  if(cost==null||!Number.isFinite(cost)||cost<0)return null;
  const format=new Intl.NumberFormat(locale,{style:"currency",currency:"USD",minimumFractionDigits:3,maximumFractionDigits:3});
  const price=format.format(cost);
  return <span className="generation-cost" title={t(label)}>{price}</span>;
}
