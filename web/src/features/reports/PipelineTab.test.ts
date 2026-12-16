// docs/SPEC.md R-3.16.12: the deals behind a row are exactly the ones its figure counts. rowQuery turns a
// row of every grouping into the deals query: the row's own id, or the deals without an owner for the
// owner row without one; a stage, pipeline or line row without an id narrows nothing beyond the scope.
import { rowQuery } from './PipelineTab';

const ID = '01900000-0000-7000-8000-0000000000c1';

describe('rowQuery', () => {
  it.each([
    ['stage', { id: ID, name: 'Lead' }, { stage: ID }],
    ['stage', { name: 'Lead' }, {}],
    ['pipeline', { id: ID, name: 'Consulting' }, { pipeline: ID }],
    ['pipeline', { name: 'Consulting' }, {}],
    ['businessLine', { id: ID, name: 'Consulting' }, { businessLine: ID }],
    ['businessLine', { name: 'Consulting' }, {}],
    ['owner', { id: ID, name: 'Olive' }, { owner: ID }],
    ['owner', { name: '' }, { unowned: true }],
  ] as const)('%s row %j asks for %j', (groupBy, key, query) => {
    expect(rowQuery(groupBy, key)).toEqual(query);
  });
});
