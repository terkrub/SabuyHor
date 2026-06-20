import { ContentPageView } from '../components/marketing/ContentPageView'
import { FEATURES_PAGE } from '../content/seo'

export function FeaturesPage() {
  return (
    <ContentPageView
      content={FEATURES_PAGE}
      path="/features"
      crumbLabel="ฟีเจอร์"
      eyebrow="ฟีเจอร์ทั้งหมด"
    />
  )
}
