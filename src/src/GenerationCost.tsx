import { useI18n } from "./i18n";

export function GenerationCost({cost}:{cost?:number|null}) {
  const {t,locale}=useI18n();
  if(cost==null||!Number.isFinite(cost)||cost<0)return null;
  const format=new Intl.NumberFormat(locale,{style:"currency",currency:"USD",minimumFractionDigits:4,maximumFractionDigits:8});
  const price=cost>0&&cost<1e-8?`<${format.format(1e-8)}`:format.format(cost);
  return <span className="generation-cost" title={t("Response cost (USD)")}>{price}</span>;
}
