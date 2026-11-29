from . import utils


class User:
    def __init__(self, name, *_):
        self.name = utils.slug(name)
