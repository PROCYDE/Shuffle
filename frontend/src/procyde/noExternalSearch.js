// Replaces algoliasearch (see changes.mjs): what users type into a search
// must not leave the installation. Every search returns no results.
const emptyResult = ({ indexName = "", query = "", params = {} } = {}) => ({
  index: indexName,
  query: params.query ?? query,
  params: "",
  hits: [],
  nbHits: 0,
  page: 0,
  nbPages: 0,
  hitsPerPage: params.hitsPerPage ?? 20,
  processingTimeMS: 0,
  exhaustiveNbHits: true,
})

const algoliasearch = () => ({
  search: async (requests = []) => ({ results: requests.map(emptyResult) }),
  searchForFacetValues: async (requests = []) =>
    requests.map(() => ({ facetHits: [], exhaustiveFacetsCount: true, processingTimeMS: 0 })),
  initIndex: (indexName) => ({
    search: async (query) => emptyResult({ indexName, query }),
  }),
  addAlgoliaAgent: () => {},
  clearCache: async () => {},
})

export default algoliasearch
export { algoliasearch, algoliasearch as liteClient }
